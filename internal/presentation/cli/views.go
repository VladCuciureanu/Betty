package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
)

// view is a result: data is its JSON, and human prints it for people.
type view[T any] struct {
	data  T
	human func(io.Writer) error
}

func (v view[T]) MarshalJSON() ([]byte, error) { return json.Marshal(v.data) }
func (v view[T]) WriteHuman(w io.Writer) error { return v.human(w) }

func withHuman[T any](data T, human func(io.Writer) error) view[T] {
	return view[T]{data: data, human: human}
}

func line(text string) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := fmt.Fprintln(w, text)
		return err
	}
}

type versionView struct{ jsonapi.Version }

func (v versionView) WriteHuman(w io.Writer) error { return line("bt " + v.Version.Version)(w) }

type helpView struct{ jsonapi.Help }

func (v helpView) WriteHuman(w io.Writer) error { return line(v.Text)(w) }

func devicesView(devices []domain.Device) view[[]jsonapi.Device] {
	return withHuman(jsonapi.FromDevices(devices), func(w io.Writer) error { return writeDevices(w, devices) })
}

func deviceView(d domain.Device) view[jsonapi.Device] {
	return withHuman(jsonapi.FromDevice(d), func(w io.Writer) error { return writeDevice(w, d) })
}

func writeDevices(w io.Writer, devices []domain.Device) error {
	sorted := slices.Clone(devices)
	slices.SortStableFunc(sorted, func(a, b domain.Device) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	for _, d := range sorted {
		rssi := ""
		if d.RSSI != nil {
			rssi = fmt.Sprintf("  %d dBm", *d.RSSI)
		}
		if _, err := fmt.Fprintf(w, "%s%s%s\n  %s\n", d.Name, deviceState(d.Paired, d.Connected), rssi, d.ID); err != nil {
			return err
		}
	}
	return nil
}

func writeDevice(w io.Writer, d domain.Device) error {
	fmt.Fprintln(w, d.Name)
	fmt.Fprintf(w, "%-12s%s\n%-12s%t\n%-12s%t\n", "id", d.ID, "paired", d.Paired, "connected", d.Connected)
	for _, endpoint := range d.Endpoints {
		if endpoint.Address != "" {
			fmt.Fprintf(w, "%-12s%s (%s)\n", "address", endpoint.Address, endpoint.Transport)
		}
	}
	if d.RSSI != nil {
		fmt.Fprintf(w, "%-12s%d dBm\n", "rssi", *d.RSSI)
	}
	if d.Identification != nil {
		model := strings.TrimSpace(d.Identification.Vendor + " " + d.Identification.Model)
		fmt.Fprintf(w, "%-12s%s (%s)\n", "identified", model, d.Identification.Confidence)
	}
	if len(d.Services) > 0 {
		fmt.Fprintln(w, "services")
		for _, service := range d.Services {
			fmt.Fprintln(w, "  "+service)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(d.Information)) {
		fmt.Fprintf(w, "%-12s%s\n", key, d.Information[key])
	}
	for _, key := range slices.Sorted(maps.Keys(d.Properties)) {
		property := d.Properties[key]
		display := property.Display
		if display == "" {
			display = string(jsonapi.EncodeValue(property.Value))
		}
		fmt.Fprintf(w, "%-12s%s\n", key, display)
	}
	if len(d.Capabilities) > 0 {
		fmt.Fprintln(w, "capabilities")
		for _, key := range slices.Sorted(maps.Keys(d.Capabilities)) {
			capability := d.Capabilities[key]
			fmt.Fprintf(w, "  %-18s %s", key, capability.Status)
			if len(capability.Values) > 0 {
				fmt.Fprintf(w, " (%s)", strings.Join(capability.Values, ", "))
			}
			if capability.RequiresConnection {
				fmt.Fprint(w, ", needs a connection")
			}
			fmt.Fprintln(w)
		}
	}
	return nil
}

func deviceState(paired, connected bool) string {
	switch {
	case connected:
		return "  connected"
	case paired:
		return "  paired"
	default:
		return ""
	}
}

func mutationView(m app.Mutation) view[jsonapi.Mutation] {
	return withHuman(jsonapi.FromMutation(m), func(w io.Writer) error {
		past := map[string]string{"pair": "Paired", "unpair": "Unpaired", "connect": "Connected", "disconnect": "Disconnected"}[m.Action]
		if !m.Changed {
			_, err := fmt.Fprintf(w, "%s was already %s\n", m.Name, strings.ToLower(past))
			return err
		}
		_, err := fmt.Fprintf(w, "%s %s\n", past, m.Name)
		return err
	})
}

// propertyText is how people read a property.
func propertyText(p domain.Property) string {
	text := p.Display
	if text == "" {
		text = string(jsonapi.EncodeValue(p.Value))
	}
	if p.Estimated && p.Resolution > 0 {
		text += fmt.Sprintf(" (estimated, ±%d)", p.Resolution)
	}
	return text
}

func propertyView(result jsonapi.PropertyResult, p domain.Property) view[jsonapi.PropertyResult] {
	return withHuman(result, func(w io.Writer) error {
		text := propertyText(p)
		if p.Correlated {
			text += " (from a nearby advertisement that probably belongs to this device)"
		}
		_, err := fmt.Fprintln(w, text)
		return err
	})
}

func propertyEntriesView(outcomes []app.PropertyOutcome) view[[]jsonapi.PropertyEntry] {
	return withHuman(jsonapi.FromPropertyOutcomes(outcomes), func(w io.Writer) error {
		for _, outcome := range outcomes {
			text := propertyText(outcome.Property)
			if outcome.Err != nil {
				text = "(" + outcome.Err.Message + ")"
			}
			if _, err := fmt.Fprintf(w, "%s: %s\n", outcome.DeviceName, text); err != nil {
				return err
			}
		}
		return nil
	})
}

func gattValueView(v jsonapi.GATTValue) view[jsonapi.GATTValue] {
	return withHuman(v, line(v.Value))
}

func gattWriteView(r app.GATTWrite) view[jsonapi.GATTWrite] {
	return withHuman(jsonapi.FromGATTWrite(r), func(w io.Writer) error {
		mode := "with response"
		if !r.WithResponse {
			mode = "without response"
		}
		_, err := fmt.Fprintf(w, "Wrote %d bytes to %s (%s)\n", r.Bytes, r.Characteristic, mode)
		return err
	})
}

func gattMTUView(m app.GATTMTU) view[jsonapi.GATTMTU] {
	return withHuman(jsonapi.FromGATTMTU(m), func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "ATT MTU %d (%d-byte values per write without response)\n", m.MTU, m.MTU-3)
		return err
	})
}

func adaptersView(adapters []domain.Adapter) view[[]jsonapi.Adapter] {
	return withHuman(jsonapi.FromAdapters(adapters), func(w io.Writer) error {
		for _, adapter := range adapters {
			if err := writeAdapter(w, adapter); err != nil {
				return err
			}
		}
		return nil
	})
}

func adapterView(adapter domain.Adapter) view[jsonapi.Adapter] {
	return withHuman(jsonapi.FromAdapter(adapter), func(w io.Writer) error { return writeAdapter(w, adapter) })
}

func writeAdapter(w io.Writer, adapter domain.Adapter) error {
	parts := []string{adapter.ID}
	if adapter.Name != "" {
		parts = append(parts, fmt.Sprintf("%q", adapter.Name))
	}
	if adapter.Address != "" {
		parts = append(parts, adapter.Address)
	}
	for _, flag := range []struct {
		name  string
		value *bool
	}{{"powered", adapter.Powered}, {"discoverable", adapter.Discoverable}, {"pairable", adapter.Pairable}} {
		switch {
		case flag.value == nil:
		case *flag.value:
			parts = append(parts, flag.name)
		default:
			parts = append(parts, "not "+flag.name)
		}
	}
	if adapter.Default {
		parts = append(parts, "(default)")
	}
	_, err := fmt.Fprintln(w, strings.Join(parts, "  "))
	return err
}

func driverActionView(action jsonapi.DriverAction) view[jsonapi.DriverAction] {
	return withHuman(action, func(w io.Writer) error {
		var err error
		switch action.Action {
		case "remove":
			_, err = fmt.Fprintf(w, "Removed driver %s\n", action.ID)
		case "export-state":
			_, err = fmt.Fprintf(w, "Exported the state of %s to %s\n", action.ID, action.File)
		case "import-state":
			_, err = fmt.Fprintf(w, "Imported the state of %s from %s\n", action.ID, action.File)
		}
		return err
	})
}

func driverChecksView(checks []domain.DriverCheck) view[[]jsonapi.DriverCheck] {
	return withHuman(jsonapi.FromDriverChecks(checks), func(w io.Writer) error {
		for _, result := range checks {
			mark := "ok  "
			if !result.Passed {
				mark = "FAIL"
			}
			text := mark + " " + result.Name
			if result.Detail != "" {
				text += ": " + result.Detail
			}
			if _, err := fmt.Fprintln(w, text); err != nil {
				return err
			}
		}
		return nil
	})
}

func capabilitiesView(c domain.Capabilities) view[jsonapi.Capabilities] {
	return withHuman(jsonapi.FromCapabilities(c), func(w io.Writer) error {
		for _, row := range []struct {
			name    string
			support domain.Support
		}{{"scan", c.Scan}, {"pair", c.Pair}, {"unpair", c.Unpair}, {"connect", c.Connect}, {"disconnect", c.Disconnect}, {"gatt", c.GATT}} {
			if _, err := fmt.Fprintf(w, "%-12s%s\n", row.name, cmp.Or(string(row.support), "unknown")); err != nil {
				return err
			}
		}
		return nil
	})
}

func gattServicesView(services []domain.GATTService) view[[]jsonapi.GATTService] {
	return withHuman(jsonapi.FromGATTServices(services), func(w io.Writer) error {
		for _, s := range services {
			if _, err := fmt.Fprintln(w, s.UUID); err != nil {
				return err
			}
		}
		return nil
	})
}

func gattCharacteristicsView(characteristics []domain.GATTCharacteristic) view[[]jsonapi.GATTCharacteristic] {
	return withHuman(jsonapi.FromGATTCharacteristics(characteristics), func(w io.Writer) error {
		for _, c := range characteristics {
			if _, err := fmt.Fprintf(w, "%s  (service %s)\n", c.UUID, c.ServiceUUID); err != nil {
				return err
			}
		}
		return nil
	})
}

func gattDescriptorsView(descriptors []domain.GATTDescriptor) view[[]jsonapi.GATTDescriptor] {
	return withHuman(jsonapi.FromGATTDescriptors(descriptors), func(w io.Writer) error {
		for _, d := range descriptors {
			if _, err := fmt.Fprintf(w, "%s  (characteristic %s)\n", d.UUID, d.CharacteristicUUID); err != nil {
				return err
			}
		}
		return nil
	})
}

func driversView(drivers []domain.Driver) view[[]jsonapi.Driver] {
	return withHuman(jsonapi.FromDrivers(drivers), func(w io.Writer) error {
		if len(drivers) == 0 {
			return line("No drivers are installed")(w)
		}
		for _, d := range drivers {
			if err := writeDriver(w, d); err != nil {
				return err
			}
		}
		return nil
	})
}

// driverView is a driver just installed or upgraded.
func driverView(d domain.Driver, action string) view[jsonapi.Driver] {
	return withHuman(jsonapi.FromDriver(d), func(w io.Writer) error {
		if _, err := fmt.Fprintf(w, "%s driver %s\n", action, d.ID); err != nil {
			return err
		}
		return writeDriver(w, d)
	})
}

func writeDriver(w io.Writer, d domain.Driver) error {
	_, err := fmt.Fprintf(w, "%s %s  (%s)\n  permissions: %s\n", d.Name, d.Version, d.ID, strings.Join(d.Permissions, ", "))
	return err
}
