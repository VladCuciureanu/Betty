package drivers

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// Manager runs installed drivers for the application: it sends each request
// to the drivers that may own the device, serves their host calls, and
// merges what they report. The catalog knows which drivers are installed;
// the pool runs their processes.
type Manager struct {
	*catalog
	*pool
	// OnDriverError, when set, receives each driver failure that Betty
	// works around rather than returns: a driver that fails to inspect
	// devices, or to take a watch that then falls back to polling. during
	// names the work, such as "inspect devices". driverID is empty when the
	// installed drivers could not be listed at all.
	OnDriverError func(ctx context.Context, driverID, during string, err error)
	// OnDriverWarning, when set, receives each warning a driver attaches to
	// an enrichment. Otherwise warnings are discarded.
	OnDriverWarning func(ctx context.Context, driverID, message string)
	hosts           Hosts
}

func New() *Manager {
	root := os.Getenv("BETTY_DRIVER_DIR")
	if root == "" {
		config, _ := os.UserConfigDir()
		root = filepath.Join(config, "betty", "drivers")
	}
	m := NewAt(root)
	m.catalog.bundled, m.catalog.systemBundled = bundledDriverRoot(), systemBundledDriverRoot()
	return m
}

func NewAt(root string) *Manager {
	m := &Manager{catalog: &catalog{root: root}, pool: &pool{}}
	m.UseHosts(Hosts{})
	return m
}

// Hosts are what drivers' host calls reach on this platform. A nil host
// makes its calls unsupported, and drivers are told so.
type Hosts struct {
	L2CAP  Host
	RFCOMM RFCOMMHost
	GATT   GATTHost
	HID    HIDHost
}

// UseHosts serves drivers' host calls with hosts.
func (m *Manager) UseHosts(hosts Hosts) {
	if hosts.L2CAP == nil {
		hosts.L2CAP = UnsupportedHost{}
	}
	if hosts.RFCOMM == nil {
		hosts.RFCOMM = UnsupportedRFCOMMHost{}
	}
	if hosts.GATT == nil {
		hosts.GATT = UnsupportedGATTHost{}
	}
	if hosts.HID == nil {
		hosts.HID = UnsupportedHIDHost{}
	}
	m.hosts = hosts
}

// hostInfo is what each request tells drivers about this host: the
// channels its hosts know they cannot open.
func (m *Manager) hostInfo() *protocol.HostInfo {
	info := &protocol.HostInfo{}
	for _, host := range []any{m.hosts.L2CAP, m.hosts.RFCOMM, m.hosts.GATT, m.hosts.HID} {
		if available, ok := host.(Availability); ok {
			info.Unavailable = append(info.Unavailable, available.Unavailable()...)
		}
	}
	return info
}

func (m *Manager) driverError(ctx context.Context, driverID, during string, err error) {
	if m.OnDriverError != nil {
		m.OnDriverError(ctx, driverID, during, err)
	}
}

// lazyHostInfo returns hostInfo, gathered once on first use, for the
// requests of one command: asking a host can be slow, such as enumerating
// devices on Windows.
func (m *Manager) lazyHostInfo() func() *protocol.HostInfo {
	return sync.OnceValue(m.hostInfo)
}

func (m *Manager) Inspect(ctx context.Context, devices []domain.Device) []domain.Device {
	return m.InspectFor(ctx, devices, "scan")
}

func (m *Manager) InspectFor(ctx context.Context, devices []domain.Device, purpose string) []domain.Device {
	installed, err := m.List()
	if err != nil {
		m.driverError(ctx, "", "inspect devices", err)
	}
	host := m.lazyHostInfo()
	for _, item := range installed {
		if ctx.Err() != nil {
			// Starting the rest would only kill them, warm ones included.
			break
		}
		if !matchesAny(item.Match, devices) {
			continue
		}
		response, err := m.call(ctx, item, protocol.Request{Protocol: protocol.Version, Type: protocol.TypeRequest, ID: "1", Method: protocol.MethodInspect, Purpose: purpose, Devices: wireDevices(devices), Host: host()}, m.inspectBudget())
		if err != nil {
			m.driverError(ctx, item.ID, "inspect devices", err)
			continue
		}
		m.relayWarnings(ctx, item.ID, response.Enrichments)
		devices = domain.ApplyEnrichments(devices, domainEnrichments(item.ID, response.Enrichments))
	}
	return devices
}

// Property asks installed drivers to perform a generic property operation.
// Drivers that do not own the selected device, or don't provide property,
// return no enrichment; when every driver asked declines that way or with
// unsupported, the error is a Declined.
func (m *Manager) Property(ctx context.Context, devices []domain.Device, method, deviceID, property string, value json.RawMessage) ([]domain.Device, bool, error) {
	installed, err := m.List()
	if err != nil {
		return devices, false, err
	}
	candidates := candidates(devices, deviceID)
	handled := false
	refused := false
	var operationErr, declined error
	host := m.lazyHostInfo()
	for _, item := range installed {
		if err := ctx.Err(); err != nil {
			if operationErr == nil {
				operationErr = err
			}
			break
		}
		if !matchesAny(item.Match, candidates) {
			continue
		}
		response, callErr := m.call(ctx, item, protocol.Request{Protocol: protocol.Version, Type: protocol.TypeRequest, ID: "1", Method: method, DeviceID: deviceID, Property: property, Value: value, Devices: wireDevices(devices), Host: host()}, 0)
		if callErr != nil {
			// `unsupported` is how a driver declines a method it doesn't
			// implement (DRIVER_PROTOCOL.md), so the request goes on to the
			// next driver, as watch does, and a decline never hides a failure.
			if domain.AsError(callErr).Code == domain.CodeUnsupported {
				if !refused {
					// A driver's own reason says more than another's silence.
					declined, refused = callErr, true
				}
			} else {
				operationErr = callErr
			}
			continue
		}
		if _, ok := response.Enrichments[deviceID]; ok {
			handled = true
		} else if declined == nil && item.Match != nil {
			// A driver whose hints match the device but that says nothing
			// about this property doesn't provide it: a decline, not a device
			// no driver knows, which a scan might change. A driver without
			// hints is asked about every device, so its silence says nothing.
			declined = domain.NewError(domain.CodeUnsupported, "%s does not provide %q for this device", item.Name, property)
		}
		m.relayWarnings(ctx, item.ID, response.Enrichments)
		if _, reported := response.Enrichments[deviceID].Properties[property]; reported && method == protocol.MethodSet {
			// What was known before the change no longer counts, however
			// exact it was.
			devices = domain.ForgetProperty(devices, deviceID, property)
		}
		devices = domain.ApplyEnrichments(devices, domainEnrichments(item.ID, response.Enrichments))
	}
	if !handled && operationErr != nil {
		return devices, false, operationErr
	}
	if !handled && declined != nil {
		return devices, false, Declined{Err: declined, Refused: refused}
	}
	return devices, handled, nil
}

// Declined is Property's error when every driver asked answered
// `unsupported` and none failed. Err keeps the first driver's reason, for
// callers that have nowhere else to turn; others may try their own sources.
type Declined = app.DriversDeclined

// relayWarnings passes each warning in enrichments to OnDriverWarning, in
// device order so that output never depends on map order.
func (m *Manager) relayWarnings(ctx context.Context, driverID string, enrichments map[string]protocol.Enrichment) {
	if m.OnDriverWarning == nil {
		return
	}
	for _, id := range slices.Sorted(maps.Keys(enrichments)) {
		for _, warning := range enrichments[id].Warnings {
			m.OnDriverWarning(ctx, driverID, warning)
		}
	}
}

func wireDevices(devices []domain.Device) []protocol.Device {
	out := make([]protocol.Device, 0, len(devices))
	for _, d := range devices {
		wire := protocol.Device{ID: d.ID, Name: d.Name, Paired: d.Paired, Connected: d.Connected, RSSI: d.RSSI, VendorID: d.VendorID, ProductID: d.ProductID, Services: d.Services, PossibleMatches: d.PossibleMatches}
		for _, e := range d.Endpoints {
			wire.Endpoints = append(wire.Endpoints, protocol.Endpoint{ID: e.ID, Transport: string(e.Transport), Address: e.Address})
		}
		for _, m := range d.ManufacturerData {
			wire.ManufacturerData = append(wire.ManufacturerData, protocol.ManufacturerData{CompanyID: m.CompanyID, Data: m.Data})
		}
		for _, s := range d.ServiceData {
			wire.ServiceData = append(wire.ServiceData, protocol.ServiceData{UUID: s.UUID, Data: s.Data})
		}
		out = append(out, wire)
	}
	return out
}

func driverErrorCode(value string) domain.ErrorCode {
	code := domain.ErrorCode(value)
	switch code {
	case domain.CodeUsage, domain.CodeNotFound, domain.CodeAmbiguous, domain.CodeUnsupported,
		domain.CodePermission, domain.CodeUnavailable, domain.CodeAuthentication,
		domain.CodeInteraction, domain.CodeDisconnected, domain.CodeDriverRequired,
		domain.CodeTimeout, domain.CodeCanceled, domain.CodeInternal:
		return code
	default:
		return domain.CodeInternal
	}
}

func hasPermission(driver protocol.Manifest, want string) bool {
	return slices.Contains(driver.Permissions, want)
}

// candidates are the device with deviceID and the devices that may be it,
// as possible matches either way: they decide which drivers may own it.
func candidates(devices []domain.Device, deviceID string) []domain.Device {
	related := []string{deviceID}
	for _, d := range devices {
		if d.ID == deviceID {
			related = append(related, d.PossibleMatches...)
		}
	}
	var out []domain.Device
	for _, d := range devices {
		if slices.Contains(related, d.ID) || slices.Contains(d.PossibleMatches, deviceID) {
			out = append(out, d)
		}
	}
	return out
}
