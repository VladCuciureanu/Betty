package cli

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/input"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"github.com/vladcuciureanu/betty/internal/presentation/serve"
)

func (c *cli) scan(ctx context.Context, _ []string) error {
	devices, err := c.service.Scan(ctx)
	if err != nil {
		return err
	}
	return c.render.Data(devicesView(devices))
}

func (c *cli) list(ctx context.Context, _ []string) error {
	devices, err := c.service.List(ctx)
	if err != nil {
		return err
	}
	return c.render.Data(devicesView(devices))
}

func (c *cli) inspect(ctx context.Context, args []string) error {
	d, err := c.service.Inspect(ctx, args[0])
	if err != nil {
		return err
	}
	return c.render.Data(deviceView(d))
}

func (c *cli) capabilities(context.Context, []string) error {
	return c.render.Data(capabilitiesView(c.service.Capabilities()))
}

// mutation returns the command that changes pairing or connection state.
func mutation(change func(*app.Service, context.Context, string) (app.Mutation, error)) func(*cli, context.Context, []string) error {
	return func(c *cli, ctx context.Context, args []string) error {
		result, err := change(c.service, ctx, args[0])
		if err != nil {
			return err
		}
		return c.render.Data(mutationView(result))
	}
}

func (c *cli) get(ctx context.Context, args []string) error {
	if c.opts.all {
		outcomes, err := c.service.GetPropertyAll(ctx, args[0])
		if err != nil {
			return err
		}
		for i := range outcomes {
			if outcomes[i].Err != nil {
				outcomes[i].Err = domain.AsError(input.WithDeadlineHint(outcomes[i].Err, timeoutHint))
			}
		}
		return c.render.Data(propertyEntriesView(outcomes))
	}
	result, err := c.service.GetProperty(ctx, args[0], args[1])
	if err != nil {
		return err
	}
	return c.render.Data(propertyView(jsonapi.FromPropertyValue(result), result.Property))
}

func (c *cli) set(ctx context.Context, args []string) error {
	result, err := c.service.SetProperty(ctx, args[0], args[1], args[2])
	if err != nil {
		return err
	}
	return c.render.Data(propertyView(jsonapi.FromSetProperty(result), result.Property))
}

func (c *cli) watch(ctx context.Context, args []string) error {
	options := app.WatchOptions{Interval: c.opts.interval, ReadTimeout: c.opts.timeout}
	return c.service.WatchProperty(ctx, args[0], args[1], options, func(event app.PropertyEvent) error {
		return c.render.Data(propertyView(jsonapi.FromPropertyEvent(event), event.Property))
	})
}

func (c *cli) gatt(ctx context.Context, args []string) error {
	device, operation, rest := args[0], args[1], args[2:]
	usage := map[string]string{
		"services":         "gatt <device> services",
		"characteristics":  "gatt <device> characteristics [service-uuid]",
		"read":             "gatt <device> read [service-uuid/]<characteristic-uuid>",
		"write":            "gatt <device> write [service-uuid/]<characteristic-uuid> <hex> [--without-response]",
		"watch":            "gatt <device> watch [service-uuid/]<characteristic-uuid>",
		"mtu":              "gatt <device> mtu",
		"descriptors":      "gatt <device> descriptors [service-uuid/]<characteristic-uuid>",
		"read-descriptor":  "gatt <device> read-descriptor [service-uuid/]<characteristic-uuid> <descriptor-uuid>",
		"write-descriptor": "gatt <device> write-descriptor [service-uuid/]<characteristic-uuid> <descriptor-uuid> <hex>",
	}
	wantArgs := map[string][2]int{"services": {0, 0}, "characteristics": {0, 1}, "read": {1, 1}, "write": {2, 2}, "watch": {1, 1}, "mtu": {0, 0},
		"descriptors": {1, 1}, "read-descriptor": {2, 2}, "write-descriptor": {3, 3}}
	limits, ok := wantArgs[operation]
	if !ok {
		return domain.NewError(domain.CodeUsage, "unknown gatt operation %q; use services, characteristics, read, write, watch, mtu, descriptors, read-descriptor, or write-descriptor", operation)
	}
	if len(rest) < limits[0] || len(rest) > limits[1] {
		return domain.NewError(domain.CodeUsage, "usage: bt %s", usage[operation])
	}
	var value []byte
	if operation == "write" || operation == "write-descriptor" {
		var err error
		if value, err = input.Hex(rest[len(rest)-1]); err != nil {
			return err
		}
	}
	s := c.service
	switch operation {
	case "services":
		services, err := s.GATT.Services(ctx, device)
		if err != nil {
			return err
		}
		return c.render.Data(gattServicesView(services))
	case "characteristics":
		service := ""
		if len(rest) == 1 {
			service = rest[0]
		}
		characteristics, err := s.GATT.Characteristics(ctx, device, service)
		if err != nil {
			return err
		}
		return c.render.Data(gattCharacteristicsView(characteristics))
	case "descriptors":
		descriptors, err := s.GATT.Descriptors(ctx, device, rest[0])
		if err != nil {
			return err
		}
		return c.render.Data(gattDescriptorsView(descriptors))
	case "read-descriptor":
		result, err := s.GATT.ReadDescriptor(ctx, device, rest[0], rest[1])
		if err != nil {
			return err
		}
		return c.render.Data(gattValueView(jsonapi.FromGATTValue(result)))
	case "write-descriptor":
		result, err := s.GATT.WriteDescriptor(ctx, device, rest[0], rest[1], value)
		if err != nil {
			return err
		}
		return c.render.Data(gattWriteView(result))
	case "mtu":
		result, err := s.GATT.MTU(ctx, device)
		if err != nil {
			return err
		}
		return c.render.Data(gattMTUView(result))
	case "read":
		result, err := s.GATT.Read(ctx, device, rest[0])
		if err != nil {
			return err
		}
		return c.render.Data(gattValueView(jsonapi.FromGATTValue(result)))
	case "write":
		result, err := s.GATT.Write(ctx, device, rest[0], value, !c.opts.withoutResponse)
		if err != nil {
			return err
		}
		return c.render.Data(gattWriteView(result))
	default: // watch
		return s.GATT.Watch(ctx, device, rest[0], func(v app.GATTValue) error {
			return c.render.Data(gattValueView(jsonapi.FromGATTNotification(v)))
		})
	}
}

func (c *cli) adapter(ctx context.Context, args []string) error {
	if len(args) == 0 {
		adapters, err := c.service.Adapters.List(ctx)
		if err != nil {
			return err
		}
		return c.render.Data(adaptersView(adapters))
	}
	if len(args) != 2 {
		return domain.NewError(domain.CodeUsage, "usage: bt adapter [power on|off | discoverable on|off | name <name>]")
	}
	change, err := input.AdapterChange(args[0], args[1])
	if err != nil {
		return err
	}
	state, err := c.service.Adapters.Set(ctx, change)
	if err != nil {
		return err
	}
	return c.render.Data(adapterView(state))
}

func (c *cli) driverCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	usage := map[string]string{
		"list":         "driver list",
		"install":      "driver install <executable>",
		"remove":       "driver remove <id>",
		"export-state": "driver export-state <id> <file>",
		"import-state": "driver import-state <id> <file>",
		"check":        "driver check <executable>",
		"upgrade":      "driver upgrade <executable>",
	}
	wantArgs := map[string]int{"list": 0, "install": 1, "upgrade": 1, "remove": 1, "export-state": 2, "import-state": 2, "check": 1}
	want, ok := wantArgs[args[0]]
	if !ok {
		return domain.NewError(domain.CodeUsage, "unknown driver operation %q; use list, install, upgrade, remove, export-state, import-state, or check", args[0])
	}
	if len(args)-1 != want {
		return domain.NewError(domain.CodeUsage, "usage: bt %s", usage[args[0]])
	}
	s := c.service
	switch args[0] {
	case "list":
		items, err := s.Drivers.List()
		if err != nil {
			return err
		}
		return c.render.Data(driversView(items))
	case "install", "upgrade":
		install := s.Drivers.Install
		if args[0] == "upgrade" {
			install = s.Drivers.Upgrade
		}
		driver, err := install(ctx, args[1])
		if e := domain.AsError(err); args[0] == "upgrade" && e != nil && e.Code == domain.CodeNotFound {
			hinted := *e
			hinted.Message += "; use bt driver install"
			return &hinted
		}
		if err != nil {
			return err
		}
		action := "Installed"
		if args[0] == "upgrade" {
			action = "Upgraded"
		}
		return c.render.Data(driverView(driver, action))
	case "check":
		results, err := s.Drivers.Check(ctx, args[1])
		if results != nil {
			if renderErr := c.render.Data(driverChecksView(results)); renderErr != nil {
				return renderErr
			}
		}
		return err
	case "remove":
		if err := s.Drivers.Remove(args[1]); err != nil {
			return err
		}
		return c.render.Data(driverActionView(jsonapi.DriverAction{ID: args[1], Action: "remove"}))
	case "export-state":
		if err := s.Drivers.ExportState(args[1], args[2]); err != nil {
			return err
		}
		return c.render.Data(driverActionView(jsonapi.DriverAction{ID: args[1], Action: "export-state", File: args[2]}))
	default: // import-state
		if err := s.Drivers.ImportState(args[1], args[2]); err != nil {
			return err
		}
		return c.render.Data(driverActionView(jsonapi.DriverAction{ID: args[1], Action: "import-state", File: args[2]}))
	}
}

func (c *cli) serve(ctx context.Context, _ []string) error {
	debug := renderer{Err: c.render.Err, Mode: JSON, Verbose: c.opts.verbose}
	return serve.Run(ctx, c.service, serve.Options{
		In: c.stdin, Out: c.render.Out, Debugf: debug.Debugf,
		Timeout: c.opts.timeout, Interval: c.opts.interval,
	})
}
