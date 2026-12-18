// Command bt is Betty's command line. main is the composition root: it
// builds the infrastructure for this platform and hands the application to
// the command line.
package main

import (
	"context"
	"os"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/backend"
	"github.com/vladcuciureanu/betty/internal/ble"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/driver"
	"github.com/vladcuciureanu/betty/internal/hid"
	"github.com/vladcuciureanu/betty/internal/hidbattery"
	"github.com/vladcuciureanu/betty/internal/l2cap"
	"github.com/vladcuciureanu/betty/internal/presentation/cli"
	"github.com/vladcuciureanu/betty/internal/rfcomm"
)

var version = "dev"

func main() {
	if hidbattery.ServeHelper(os.Args[1:], os.Stdout) {
		return
	}
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, version, connect))
}

// connect builds the application on this platform's Bluetooth stack.
func connect(setup cli.Setup) (*app.Service, func(), error) {
	radio := backend.New(backend.PairingIO{In: setup.PairingIn, Out: setup.PairingOut})
	client := ble.New()
	if setup.Adapter != "" {
		if err := selectAdapter(radio, client, setup.Adapter); err != nil {
			return nil, nil, err
		}
	}
	drivers := driver.New()
	drivers.SetHost(l2cap.New())
	drivers.SetRFCOMMHost(rfcomm.New())
	drivers.SetGATTHost(client.DriverHost())
	drivers.SetHIDHost(hid.New())
	// One process per driver serves the whole command.
	drivers.SetReuse(true)
	drivers.OnInspectError = func(ctx context.Context, id string, err error) {
		app.ReporterFrom(ctx).Warn("driver %s failed to inspect devices: %v", id, err)
	}
	drivers.OnDriverWarning = func(ctx context.Context, _, message string) {
		app.ReporterFrom(ctx).Warn("%s", message)
	}
	if setup.Debugf != nil {
		drivers.OnDriverLog = func(id, line string) { setup.Debugf("driver %s: %s", id, line) }
	}
	ports := app.Ports{
		Radio:     radio,
		GATT:      client,
		Batteries: hidbattery.Source{Provider: hidbattery.New()},
		Drivers:   driver.Port{Manager: drivers},
	}
	if adapters, ok := radio.(app.AdapterControl); ok {
		ports.Adapters = adapters
	}
	return app.New(ports), drivers.Close, nil
}

// selectAdapter points the backend and the BLE client at the adapter id.
// Only Linux has more than one adapter to choose from.
func selectAdapter(radio backend.Backend, client *ble.TinyGo, id string) error {
	selector, ok := radio.(backend.AdapterSelector)
	if !ok {
		return domain.NewError(domain.CodeUnsupported, "--adapter works only on Linux; this platform uses one Bluetooth adapter")
	}
	if err := selector.SelectAdapter(id); err != nil {
		return err
	}
	return client.UseAdapter(id)
}
