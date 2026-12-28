package app

import (
	"context"
	"errors"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// PropertyValue is a property read from, or written to, one device.
type PropertyValue struct {
	DeviceID   string
	DeviceName string
	Name       string
	domain.Property
}

func newPropertyValue(d domain.Device, name string, p domain.Property) (PropertyValue, error) {
	if p.Value.IsZero() {
		return PropertyValue{}, domain.NewError(domain.CodeInternal, "%s returned no valid value for %s", d.Name, name)
	}
	return PropertyValue{DeviceID: d.ID, DeviceName: d.Name, Name: name, Property: p}, nil
}

// PropertyOutcome is one device's result of GetPropertyAll: the property,
// or the error that kept Betty from reading it.
type PropertyOutcome struct {
	DeviceID   string
	DeviceName string
	Name       string
	// Property is set when Err is nil.
	Property domain.Property
	Err      *domain.Error
}

// GetProperty reads property name of the device query names, asking drivers
// first and then standard GATT services.
func (s *Service) GetProperty(ctx context.Context, query, name string) (PropertyValue, error) {
	var result PropertyValue
	err := s.withDevice(ctx, query, func(devices []domain.Device, d domain.Device) error {
		var err error
		result, err = s.readProperty(ctx, devices, d, name)
		return err
	})
	return result, err
}

// GetPropertyAll reads name from every known device, one at a time. Each
// device gets an equal share of the time left, so one that doesn't answer
// can't starve the rest.
func (s *Service) GetPropertyAll(ctx context.Context, name string) ([]PropertyOutcome, error) {
	devices, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	outcomes := make([]PropertyOutcome, 0, len(devices))
	for i, d := range devices {
		readCtx, cancel, budget := ctx, context.CancelFunc(func() {}), time.Duration(0)
		if deadline, ok := ctx.Deadline(); ok {
			budget = max(time.Until(deadline)/time.Duration(len(devices)-i), time.Second)
			readCtx, cancel = context.WithTimeout(ctx, budget)
		}
		result, err := s.readProperty(readCtx, devices, d, name)
		cancel()
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		outcome := PropertyOutcome{DeviceID: d.ID, DeviceName: d.Name, Name: name}
		if err != nil {
			outcome.Err = domain.AsError(ClassifyContextError(err, context.WithoutCancel(ctx), budget))
		} else {
			outcome.Property = result.Property
		}
		outcomes = append(outcomes, outcome)
		if ctx.Err() != nil {
			// The command's time ran out: keep what was read, and report
			// the devices left unread as timed out.
			for _, rest := range devices[i+1:] {
				timedOut := domain.NewError(domain.CodeTimeout, "no time was left to read %s", name)
				outcomes = append(outcomes, PropertyOutcome{DeviceID: rest.ID, DeviceName: rest.Name, Name: name, Err: timedOut})
			}
			break
		}
	}
	return outcomes, nil
}

// readProperty reads name from d, asking drivers first and then standard
// GATT services. It returns needsDiscovery when a scan might help.
func (s *Service) readProperty(ctx context.Context, devices []domain.Device, d domain.Device, name string) (PropertyValue, error) {
	if err := d.RequireConnection(name, "reading"); err != nil {
		return PropertyValue{}, err
	}
	var declined DriversDeclined
	handled := false
	if s.ports.Drivers != nil {
		updated, driverHandled, err := s.ports.Drivers.GetProperty(ctx, devices, d.ID, name)
		handled = driverHandled
		switch {
		case errors.As(err, &declined):
			// Every driver asked said it doesn't read this, so Betty's own
			// sources below decide.
		case err != nil && domain.AsError(err).Retryable:
			// A driver may need devices that only a scan reports, such as
			// the advertisements macOS Apple Audio battery readings come
			// from, so a read that failed for now is tried once more after
			// a scan.
			return PropertyValue{}, needsDiscovery(err)
		case err != nil:
			return PropertyValue{}, err
		}
		if found, ok := domain.FindDevice(updated, d.ID); ok {
			d = found
		}
	}
	if property, ok := d.Properties[name]; ok {
		ReporterFrom(ctx).Debugf("%s of %s from %s", name, d.ID, property.Source)
		return newPropertyValue(d, name, property)
	}
	if capability, ok := d.Capabilities[name]; ok && capability.Status != domain.StatusAvailable {
		return PropertyValue{}, domain.NewError(domain.CodeUnsupported, "%s on %s is %s: %s", name, d.Name, capability.Status, capability.Reason)
	}
	switch {
	case name == "battery":
		return s.readGATTBattery(ctx, d)
	case domain.DeviceInformationField(name) != "":
		return s.readDeviceInformation(ctx, d, name)
	case !s.hasDrivers():
		return PropertyValue{}, domain.NewError(domain.CodeDriverRequired, "no installed driver provides %q; Betty itself reads only battery and Device Information properties", name)
	case declined.Refused && !hasBLE(d):
		// The driver may have needed GATT, and an OS that remembers a BLE
		// device, as BlueZ does, lists it without its BLE endpoint until a
		// scan finds it again.
		return PropertyValue{}, needsDiscovery(declined.Err)
	case declined.Err != nil:
		// The drivers' own reason, without a scan: they answered.
		return PropertyValue{}, declined.Err
	default:
		return PropertyValue{}, scanMightHelp(d, !handled, domain.NewError(domain.CodeUnsupported, "%s does not expose %q", d.Name, name))
	}
}

func (s *Service) readGATTBattery(ctx context.Context, d domain.Device) (PropertyValue, error) {
	address, err := requireBLE(d)
	if err != nil {
		return PropertyValue{}, err
	}
	value, err := s.ports.GATT.Read(ctx, address, domain.BatteryLevelCharacteristic)
	if err != nil {
		return PropertyValue{}, err
	}
	battery, ok := domain.ParseBatteryLevel(value)
	if !ok {
		return PropertyValue{}, domain.NewError(domain.CodeUnsupported, "%s returned an invalid Battery Level", d.Name)
	}
	property := battery.Property()
	property.Source = domain.Source{Kind: domain.SourceGATT}
	return newPropertyValue(d, "battery", property)
}

func (s *Service) readDeviceInformation(ctx context.Context, d domain.Device, name string) (PropertyValue, error) {
	address, err := requireBLE(d)
	if err != nil {
		return PropertyValue{}, err
	}
	information, err := s.readDeviceInformationService(ctx, address)
	if err != nil {
		return PropertyValue{}, err
	}
	value, ok := information[domain.DeviceInformationField(name)]
	if !ok {
		return PropertyValue{}, domain.NewError(domain.CodeUnsupported, "%s does not report %s", d.Name, name)
	}
	return newPropertyValue(d, name, domain.Property{Value: domain.TextValue(value), Display: value, Source: domain.Source{Kind: domain.SourceGATT}})
}

// readDeviceInformationService reads and decodes the Device Information
// Service at address.
func (s *Service) readDeviceInformationService(ctx context.Context, address string) (map[string]string, error) {
	characteristics, err := s.ports.GATT.ReadService(ctx, address, domain.DeviceInformationService)
	if err != nil {
		return nil, err
	}
	return domain.DecodeDeviceInformation(characteristics), nil
}

func (s *Service) hasDrivers() bool {
	if s.ports.Drivers == nil || s.ports.Registry == nil {
		return false
	}
	items, err := s.ports.Registry.List()
	return err == nil && len(items) > 0
}

func hasBLE(d domain.Device) bool {
	_, ok := d.BLEAddress()
	return ok
}

// scanMightHelp asks for a scan only when one could change the answer for
// d: no driver has spoken for it (unclaimed) and it has no advertisement
// data yet, which drivers may recognise it by. Otherwise err stands, so a
// mistyped property fails at once instead of after a scan.
func scanMightHelp(d domain.Device, unclaimed bool, err error) error {
	if unclaimed && !d.Advertised() {
		return needsDiscovery(err)
	}
	return err
}

// SetProperty changes property name of the device query names to input,
// a value as text, and returns the value the driver reports afterwards.
// Its Verified says whether the driver read it back from the device.
func (s *Service) SetProperty(ctx context.Context, query, name, input string) (PropertyValue, error) {
	var result PropertyValue
	err := s.withDevice(ctx, query, func(devices []domain.Device, d domain.Device) error {
		capability, ok := d.Capabilities[name]
		if !ok {
			if !s.hasDrivers() {
				return domain.NewError(domain.CodeDriverRequired, "no installed driver can set %q", name)
			}
			return scanMightHelp(d, d.Identification == nil, domain.NewError(domain.CodeUnsupported, "%s does not expose %q", d.Name, name))
		}
		if capability.Status != domain.StatusAvailable || !capability.Writable {
			return domain.NewError(domain.CodeUnsupported, "%s on %s is not writable: %s", name, d.Name, capability.Reason)
		}
		if err := d.RequireConnection(name, "setting"); err != nil {
			return err
		}
		value, err := capability.ParseInput(name, input)
		if err != nil {
			return err
		}
		if s.ports.Drivers == nil {
			return domain.NewError(domain.CodeDriverRequired, "no installed driver can set %q", name)
		}
		devices, handled, err := s.ports.Drivers.SetProperty(ctx, devices, d.ID, name, value)
		if err != nil {
			return err
		}
		if !handled {
			return domain.NewError(domain.CodeUnsupported, "no installed driver can set %s on %s", name, d.Name)
		}
		if d, ok = domain.FindDevice(devices, d.ID); !ok {
			return domain.NewError(domain.CodeInternal, "the drivers lost %s while setting %s", query, name)
		}
		property, ok := d.Properties[name]
		if !ok {
			return domain.NewError(domain.CodeUnsupported, "the driver did not verify %s after writing it", name)
		}
		if result, err = newPropertyValue(d, name, property); err != nil {
			return err
		}
		if !property.Verified {
			ReporterFrom(ctx).Warn("the driver reports %s as requested, not as read back from %s", name, d.Name)
		}
		return nil
	})
	return result, err
}
