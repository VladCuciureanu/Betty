package app

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

const (
	// lookupScanLimit bounds the scan a use case runs when the device it
	// needs is not among the devices the OS already knows. It is long enough
	// to find a Classic device on a stack that alternates LE scanning with
	// Classic inquiry; see Radio.
	lookupScanLimit = 8 * time.Second
	// scanReserve is left of the deadline after a scan, for the work that
	// follows it.
	scanReserve = time.Second
	// unboundedScan is how long a scan runs when ctx has no deadline.
	unboundedScan = 10 * time.Second
)

// List returns the devices the OS already knows, without scanning, with
// what batteries and drivers add.
func (s *Service) List(ctx context.Context) ([]domain.Device, error) {
	devices, err := s.ports.Radio.List(ctx)
	if err != nil {
		return nil, err
	}
	return s.enrich(ctx, devices, InspectList), nil
}

// Scan discovers nearby devices, over the platform and BLE at once, until
// ctx's deadline less a reserve.
func (s *Service) Scan(ctx context.Context) ([]domain.Device, error) {
	return s.discover(ctx, nil, 0)
}

// Inspect returns the device query names, with its Device Information when
// it has a BLE endpoint.
func (s *Service) Inspect(ctx context.Context, query string) (domain.Device, error) {
	var out domain.Device
	err := s.withDevice(ctx, query, func(_ []domain.Device, d domain.Device) error {
		if address, ok := d.BLEAddress(); ok {
			information, err := s.readDeviceInformationService(ctx, address)
			if err != nil {
				ReporterFrom(ctx).Debugf("reading Device Information from %s failed: %v", d.ID, err)
			} else {
				d.Information = information
			}
		}
		out = d
		return nil
	})
	return out, err
}

// discoveryNeeded marks an operation that failed on known devices but might
// succeed with devices found by an active scan.
type discoveryNeeded struct{ err error }

func (e discoveryNeeded) Error() string { return e.err.Error() }
func (e discoveryNeeded) Unwrap() error { return e.err }

// needsDiscovery wraps err to ask withDevice to scan and retry once.
func needsDiscovery(err error) error { return discoveryNeeded{err} }

// withDevice resolves query and runs op on the device. It first tries the
// devices the OS already knows, which is fast. It scans and retries once when
// the query matches no known device, or when op returns needsDiscovery, for
// example because it needs a BLE endpoint that only a scan reports.
func (s *Service) withDevice(ctx context.Context, query string, op func(devices []domain.Device, d domain.Device) error) error {
	report := ReporterFrom(ctx)
	raw, err := s.ports.Radio.List(ctx)
	var devices []domain.Device
	if err != nil {
		report.Debugf("listing known devices failed (%v); scanning instead", err)
	} else {
		devices = s.enrich(ctx, raw, InspectList)
		d, resolveErr := domain.Resolve(devices, query)
		switch {
		case resolveErr == nil:
			opErr := op(devices, d)
			var retry discoveryNeeded
			if !errors.As(opErr, &retry) {
				return opErr
			}
			report.Debugf("%s: %v; scanning for more endpoints", d.ID, retry.err)
		case domain.AsError(resolveErr).Code != domain.CodeNotFound:
			return resolveErr
		default:
			report.Debugf("%q is not a known device; scanning", query)
		}
	}
	devices, err = s.discover(ctx, raw, lookupScanLimit)
	if err != nil {
		return err
	}
	d, err := domain.Resolve(devices, query)
	if err != nil {
		return err
	}
	err = op(devices, d)
	var retry discoveryNeeded
	if errors.As(err, &retry) {
		return retry.err
	}
	return err
}

// refresh returns devices and d, one of them, with the state and properties
// the OS reports for d now, such as an updated battery level, keeping the
// endpoints a scan found. A device the OS no longer lists (see Radio) keeps
// none of the OS's earlier properties, so they are read from the device
// again.
func (s *Service) refresh(ctx context.Context, devices []domain.Device, d domain.Device) ([]domain.Device, domain.Device) {
	raw, err := s.ports.Radio.List(ctx)
	if err != nil {
		return devices, d
	}
	current, ok := domain.FindDevice(s.attachBatteries(ctx, domain.MergeDevices(raw)), d.ID)
	if ok {
		d.Paired, d.Connected, d.Properties = current.Paired, current.Connected, current.Properties
		// Keep capabilities that drivers added when the device was resolved.
		capabilities := maps.Clone(d.Capabilities)
		if capabilities == nil {
			capabilities = map[string]domain.DeviceCapability{}
		}
		maps.Copy(capabilities, current.Capabilities)
		d.Capabilities = capabilities
	} else {
		d.Connected, d.Properties = false, nil
	}
	// Drivers read the device from the list, so it must hold the same state.
	devices = slices.Clone(devices)
	if i := slices.IndexFunc(devices, func(other domain.Device) bool { return other.ID == d.ID }); i >= 0 {
		devices[i] = d
	}
	return devices, d
}

// enrich deduplicates raw devices and adds batteries and driver data.
// Merging must happen before enrichment, because merging keeps only the
// first entry's properties.
func (s *Service) enrich(ctx context.Context, raw []domain.Device, purpose InspectPurpose) []domain.Device {
	devices := s.attachBatteries(ctx, domain.MergeDevices(raw))
	if s.ports.Drivers != nil {
		devices = s.ports.Drivers.Inspect(ctx, devices, purpose)
	}
	return devices
}

// discover scans with the platform and BLE at the same time, for at most
// limit (0 for no limit beyond ctx's deadline), and merges the results into
// base, the raw devices already known. When one scan fails and the other
// succeeds, the failure becomes a warning.
func (s *Service) discover(ctx context.Context, base []domain.Device, limit time.Duration) ([]domain.Device, error) {
	select {
	case s.scans <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	type result struct {
		devices []domain.Device
		err     error
	}
	// The budget starts once the scan slot is free, so waiting for another
	// request's scan doesn't use it up.
	budget := scanBudget(ctx)
	if limit > 0 {
		budget = min(limit, budget)
	}
	scanCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	osResult, bleResult := make(chan result, 1), make(chan result, 1)
	go func() { d, err := guardScan(scanCtx, s.ports.Radio.Scan); osResult <- result{d, err} }()
	go func() { d, err := guardScan(scanCtx, s.ports.GATT.Scan); bleResult <- result{d, err} }()
	// Some platform scans, such as a Windows inquiry, ignore scanCtx and
	// overrun it. Wait for them only while the request itself lasts, and hold
	// the scan slot until both have really finished, so the next scan never
	// overlaps this one.
	var fromOS, fromBLE result
	finished := make(chan struct{})
	go func() {
		// Merge in a fixed order, OS first, so that output never depends
		// on which scan finished first.
		fromOS, fromBLE = <-osResult, <-bleResult
		close(finished)
		<-s.scans
	}()
	select {
	case <-finished:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if fromOS.err != nil && fromBLE.err != nil {
		return nil, fromOS.err
	}
	report := ReporterFrom(ctx)
	if fromOS.err != nil {
		report.Warn("system Bluetooth scan failed: %v", fromOS.err)
	}
	if fromBLE.err != nil {
		report.Warn("BLE scan failed: %v", fromBLE.err)
	}
	return s.enrich(ctx, domain.MergeDevices(base, fromOS.devices, fromBLE.devices), InspectScan), nil
}

// scanBudget is how long a scan may run before ctx's deadline, leaving
// scanReserve for the work after it.
func scanBudget(ctx context.Context) time.Duration {
	deadline, ok := ctx.Deadline()
	if !ok {
		return unboundedScan - scanReserve
	}
	remaining := time.Until(deadline)
	if remaining > 2*scanReserve {
		return remaining - scanReserve
	}
	return remaining / 2
}

func (s *Service) attachBatteries(ctx context.Context, devices []domain.Device) []domain.Device {
	if s.ports.Batteries == nil {
		return devices
	}
	readings, err := s.ports.Batteries.Batteries(ctx)
	if err != nil {
		ReporterFrom(ctx).Debugf("reading HID batteries failed: %v", err)
		return devices
	}
	return domain.AttachBatteries(devices, readings)
}

// errNoBLEEndpoint is the cause of requireBLE's error.
var errNoBLEEndpoint = errors.New("no discoverable BLE endpoint")

// requireBLE returns d's BLE address, or asks for a scan when d has none yet.
func requireBLE(d domain.Device) (string, error) {
	if address, ok := d.BLEAddress(); ok {
		return address, nil
	}
	err := domain.NewError(domain.CodeUnsupported, "%s has no discoverable BLE endpoint; GATT needs one", d.Name)
	err.Cause = errNoBLEEndpoint
	return "", needsDiscovery(err)
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// guardScan runs scan in its own goroutine's safety net: a panic there
// would otherwise end the process, since nothing up the stack can recover it.
func guardScan(ctx context.Context, scan func(context.Context) ([]domain.Device, error)) (devices []domain.Device, err error) {
	defer func() {
		if r := recover(); r != nil {
			devices, err = nil, Recovered(r)
		}
	}()
	return scan(ctx)
}

// DeviceKey names the device query resolves to among the OS's known
// devices, so callers can tell two queries for one device apart from two
// devices without scanning. It asks the drivers only when the OS's own
// names don't settle it. A query that resolves to no single known device
// names itself, in lowercase.
func (s *Service) DeviceKey(ctx context.Context, query string) string {
	raw, err := s.ports.Radio.List(ctx)
	if err != nil {
		return strings.ToLower(query)
	}
	devices := domain.MergeDevices(raw)
	if d, err := domain.Resolve(devices, query); err == nil {
		return d.ID
	}
	// Drivers name devices the OS knows only by address and tell apart
	// devices that share a name, as the operation itself will see them.
	if s.ports.Drivers != nil {
		if d, err := domain.Resolve(s.ports.Drivers.Inspect(ctx, devices, InspectList), query); err == nil {
			return d.ID
		}
	}
	return strings.ToLower(query)
}
