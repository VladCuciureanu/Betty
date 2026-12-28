package app

import (
	"context"
	"errors"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// WatchOptions paces a watch that polls.
type WatchOptions struct {
	// Interval is the time between polls.
	Interval time.Duration
	// ReadTimeout bounds each read, as a command's timeout bounds it.
	ReadTimeout time.Duration
	// Exclusive, when set, is held around each polled read, so the read
	// takes its turn with other work on the device.
	Exclusive func(context.Context) (release func(), err error)
	// Describe, when set, words a failed read for its warning, such as with
	// how to allow longer.
	Describe func(error) error
}

// PropertyEvent is a property a watch reports: "snapshot" first, then
// "changed" for each new value.
type PropertyEvent struct {
	Event string
	PropertyValue
}

// WatchProperty reports property name of the device query names once, then
// again whenever its value changes, until ctx ends. A driver that can push
// changes is used; otherwise the property is polled, reusing the resolved
// device refreshed from the OS's known devices, so polling does not rescan.
// Retryable failures are reported as warnings and polling continues.
func (s *Service) WatchProperty(ctx context.Context, query, name string, options WatchOptions, emit func(PropertyEvent) error) error {
	if handled, err := s.watchThroughDriver(ctx, query, name, options, emit); handled || err != nil {
		return err
	}
	report := ReporterFrom(ctx)
	var devices []domain.Device
	var device domain.Device
	// reachedBLE records that the device had a BLE endpoint during this watch.
	resolved, reachedBLE := false, false
	// A value always differs from the zero Value.
	var previous domain.Value
	event := "snapshot"
	// poll is one read. It gives up its turn however it ends, a panic
	// included, so it can't keep other work from the device.
	poll := func() (result PropertyValue, err error) {
		readCtx, cancel := context.WithTimeout(ctx, options.ReadTimeout)
		defer cancel()
		if options.Exclusive != nil {
			release, err := options.Exclusive(readCtx)
			if err != nil {
				// Waiting for the device used up the read's time.
				return PropertyValue{}, err
			}
			defer release()
		}
		if resolved {
			devices, device = s.refresh(readCtx, devices, device)
			return s.readProperty(readCtx, devices, device, name)
		}
		err = s.withDevice(readCtx, query, func(all []domain.Device, d domain.Device) error {
			if _, ok := d.BLEAddress(); ok {
				reachedBLE = true
			}
			var readErr error
			result, readErr = s.readProperty(readCtx, all, d, name)
			if readErr == nil {
				devices, device, resolved = all, d, true
			}
			return readErr
		})
		return result, err
	}
	for {
		result, err := poll()
		if retry := (discoveryNeeded{}); resolved && errors.As(err, &retry) {
			// The device needs an endpoint only a scan reports, such as after
			// the OS stopped listing it (see Radio), so resolve it again,
			// which may scan.
			report.Debugf("%s: %v; resolving it again", device.ID, retry.err)
			resolved = false
			continue
		}
		// The watch itself has no deadline, so a read that runs out of time
		// is classified here, where its own timeout is known.
		err = ClassifyContextError(err, ctx, options.ReadTimeout)
		switch {
		case ctx.Err() != nil:
			return nil
		case err != nil && !domain.AsError(err).Retryable && !(reachedBLE && errors.Is(err, errNoBLEEndpoint)):
			// A device that this watch has reached over BLE may only be
			// missing from a scan, such as while another connection holds
			// it and it stops advertising, so that failure is retried.
			return err
		case err != nil:
			if options.Describe != nil {
				err = options.Describe(err)
			}
			report.Warn("reading %s failed, retrying: %v", name, err)
			resolved = false
		case !result.Value.Equal(previous):
			if err := emit(PropertyEvent{Event: event, PropertyValue: result}); err != nil {
				return err
			}
			previous, event = result.Value, "changed"
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(options.Interval):
		}
	}
}

// watchThroughDriver offers the watch to the drivers, which can push each
// change instead of being polled. handled is false when none takes it.
func (s *Service) watchThroughDriver(ctx context.Context, query, name string, options WatchOptions, emit func(PropertyEvent) error) (handled bool, err error) {
	if !s.hasDrivers() {
		return false, nil
	}
	resolveCtx, cancel := context.WithTimeout(ctx, options.ReadTimeout)
	var devices []domain.Device
	var device domain.Device
	err = s.withDevice(resolveCtx, query, func(all []domain.Device, d domain.Device) error {
		devices, device = all, d
		return nil
	})
	cancel()
	err = ClassifyContextError(err, ctx, options.ReadTimeout)
	switch {
	case ctx.Err() != nil:
		return true, nil
	case err != nil && (domain.AsError(err).Retryable || domain.AsError(err).Code == domain.CodeNotFound):
		// Polling reports a failure and retries, and looks once more for a
		// device that may only just have been switched on.
		return false, nil
	case err != nil:
		return true, err
	}
	// Polling reports the missing connection and waits for it.
	if device.RequireConnection(name, "watching") != nil {
		return false, nil
	}
	// A value always differs from the zero Value.
	var previous domain.Value
	event := "snapshot"
	handled, err = s.ports.Drivers.Watch(ctx, devices, device.ID, name, func(updated []domain.Device) error {
		d, ok := domain.FindDevice(updated, device.ID)
		if !ok {
			return nil
		}
		property, ok := d.Properties[name]
		if !ok {
			return nil
		}
		result, err := newPropertyValue(d, name, property)
		if err != nil || result.Value.Equal(previous) {
			return err
		}
		current := event
		previous, event = result.Value, "changed"
		return emit(PropertyEvent{Event: current, PropertyValue: result})
	})
	if ctx.Err() != nil {
		// Interrupting a watch is how it is meant to end.
		return true, nil
	}
	return handled, err
}

// DeviceEvent is one change to the devices the OS knows, a snapshot of
// them, or a warning about a failed poll.
type DeviceEvent struct {
	// Event is "snapshot", a domain.DeviceChange event, or "" for a
	// warning.
	Event   string
	Device  *domain.Device
	Devices []domain.Device
	Warning string
}

// WatchDevices polls the OS's known devices, which needs no scan, and
// reports a snapshot and then each change, until ctx ends or emit fails.
// The devices are those List returns: merged, with batteries and what
// drivers add.
func (s *Service) WatchDevices(ctx context.Context, interval time.Duration, emit func(DeviceEvent) error) error {
	var previous map[string]domain.Device
	for {
		raw, err := s.ports.Radio.List(ctx)
		if ctx.Err() != nil {
			return nil
		}
		var events []DeviceEvent
		if err != nil {
			events = append(events, DeviceEvent{Warning: "listing devices failed, retrying: " + err.Error()})
		} else {
			devices := s.enrich(ctx, raw, InspectList)
			if ctx.Err() != nil {
				// Drivers were cut short, so the devices may lack the names
				// they give, which is not a change to report.
				return nil
			}
			current := map[string]domain.Device{}
			for _, d := range devices {
				current[d.ID] = d
			}
			if previous == nil {
				events = append(events, DeviceEvent{Event: "snapshot", Devices: nonNil(devices)})
			} else {
				for _, change := range domain.DeviceChanges(previous, current) {
					events = append(events, DeviceEvent{Event: change.Event, Device: &change.Device})
				}
			}
			previous = current
		}
		for _, e := range events {
			if err := emit(e); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}
