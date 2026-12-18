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
	stack := platform.New(platform.PairingIO{In: setup.PairingIn, Out: setup.PairingOut})
	client := ble.New()
	local := ""
	if setup.Adapter != "" {
		address, err := chooseAdapter(stack, client, setup.Adapter)
		if err != nil {
			return nil, nil, err
		}
		local = address
	}
	l2capHost, err := l2cap.New(local)
	if err != nil {
		return nil, nil, err
	}
	rfcommHost, err := rfcomm.New(local)
	if err != nil {
		return nil, nil, err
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
		Radio:     stack.Radio,
		Adapters:  stack.Adapters,
		GATT:      client,
		Batteries: battery.Source{Provider: battery.New(true)},
		Drivers:   drivers.Port{Manager: manager},
		Registry:  drivers.Port{Manager: manager},
	}
	return app.New(ports), manager.Close, nil
}

// chooseAdapter points the radio and the BLE client at the adapter id and
// returns its address, which driver channels then leave from. Only Linux
// has more than one adapter to choose from.
func chooseAdapter(stack platform.Stack, client *ble.TinyGo, id string) (string, error) {
	if stack.SelectAdapter == nil {
		return "", domain.NewError(domain.CodeUnsupported, "--adapter works only on Linux; this platform uses one Bluetooth adapter")
	}
	if err := stack.SelectAdapter(id); err != nil {
		return "", err
	}
	if err := client.UseAdapter(id); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	adapters, err := stack.Adapters.Adapters(ctx)
	if err != nil {
		return "", err
	}
	for _, adapter := range adapters {
		if adapter.ID == id && adapter.Address != "" {
			return adapter.Address, nil
		}
	}
	return "", domain.NewError(domain.CodeNotFound, "adapter %q has no address", id)
}
