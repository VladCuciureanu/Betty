// Command bt is Betty's command line. main is the composition root: it
// builds the infrastructure for this platform and hands the application to
// the command line.
package main

import (
	"context"
	"os"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/battery"
	"github.com/vladcuciureanu/betty/internal/infra/ble"
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
	"github.com/vladcuciureanu/betty/internal/infra/hid"
	"github.com/vladcuciureanu/betty/internal/infra/l2cap"
	"github.com/vladcuciureanu/betty/internal/infra/platform"
	"github.com/vladcuciureanu/betty/internal/infra/rfcomm"
	"github.com/vladcuciureanu/betty/internal/presentation/cli"
)

var version = "dev"

func main() {
	if battery.ServeHelper(os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, version, connect))
}

// connect builds the application on this platform's Bluetooth stack.
func connect(setup cli.Setup) (*app.Service, func(), error) {
	radio := platform.New(platform.PairingIO{In: setup.PairingIn, Out: setup.PairingOut})
	client := ble.New()
	if setup.Adapter != "" {
		if err := selectAdapter(radio, client, setup.Adapter); err != nil {
			return nil, nil, err
		}
	}
	l2capHost, rfcommHost := l2cap.New(), rfcomm.New()
	if setup.Adapter != "" {
		if err := bindChannels(radio, setup.Adapter, l2capHost, rfcommHost); err != nil {
			return nil, nil, err
		}
	}
	manager := drivers.New()
	manager.SetHost(l2capHost)
	manager.SetRFCOMMHost(rfcommHost)
	manager.SetGATTHost(client.DriverHost())
	manager.SetHIDHost(hid.New())
	// One process per driver serves the whole command.
	manager.SetReuse(true)
	manager.OnDriverError = func(ctx context.Context, id, during string, err error) {
		if id == "" {
			app.ReporterFrom(ctx).Warn("could not list drivers to %s: %v", during, err)
			return
		}
		app.ReporterFrom(ctx).Warn("driver %s failed to %s: %v", id, during, err)
	}
	manager.OnDriverWarning = func(ctx context.Context, _, message string) {
		app.ReporterFrom(ctx).Warn("%s", message)
	}
	if setup.Debugf != nil {
		manager.OnDriverLog = func(id, line string) { setup.Debugf("driver %s: %s", id, line) }
	}
	ports := app.Ports{
		Radio:     radio,
		GATT:      client,
		Batteries: battery.Source{Provider: battery.New(true)},
		Drivers:   drivers.Port{Manager: manager},
		Registry:  drivers.Port{Manager: manager},
	}
	if adapters, ok := radio.(app.AdapterControl); ok {
		ports.Adapters = adapters
	}
	return app.New(ports), manager.Close, nil
}

// selectAdapter points the backend and the BLE client at the adapter id.
// Only Linux has more than one adapter to choose from.
// bindChannels makes the driver channel hosts that can choose an adapter
// leave from the one with id, as the radio and BLE do.
func bindChannels(radio platform.Backend, id string, hosts ...any) error {
	control, ok := radio.(app.AdapterControl)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	adapters, err := control.Adapters(ctx)
	if err != nil {
		return err
	}
	for _, adapter := range adapters {
		if adapter.ID != id || adapter.Address == "" {
			continue
		}
		for _, host := range hosts {
			if binder, ok := host.(interface{ UseAdapter(string) error }); ok {
				if err := binder.UseAdapter(adapter.Address); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return domain.NewError(domain.CodeNotFound, "adapter %q has no address", id)
}

func selectAdapter(radio platform.Backend, client *ble.TinyGo, id string) error {
	selector, ok := radio.(platform.AdapterSelector)
	if !ok {
		return domain.NewError(domain.CodeUnsupported, "--adapter works only on Linux; this platform uses one Bluetooth adapter")
	}
	if err := selector.SelectAdapter(id); err != nil {
		return err
	}
	return client.UseAdapter(id)
}
