// Package jsonapi defines the JSON that bt --json and bt serve print, as
// docs/JSON_API.md documents it, and maps domain and application values to
// it. Changing a type here changes Betty's public contract.
package jsonapi

import (
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// SchemaVersion is the version of every JSON envelope and message Betty
// prints.
const SchemaVersion = 1

type Device struct {
	ID               string                      `json:"id"`
	Name             string                      `json:"name"`
	Paired           bool                        `json:"paired"`
	Connected        bool                        `json:"connected"`
	RSSI             *int16                      `json:"rssi,omitempty"`
	VendorID         *uint16                     `json:"vendor_id,omitempty"`
	ProductID        *uint16                     `json:"product_id,omitempty"`
	Services         []string                    `json:"services,omitempty"`
	Information      map[string]string           `json:"information,omitempty"`
	ManufacturerData []ManufacturerData          `json:"manufacturer_data,omitempty"`
	ServiceData      []ServiceData               `json:"service_data,omitempty"`
	Identification   *Identification             `json:"identification,omitempty"`
	PossibleMatches  []string                    `json:"possible_matches,omitempty"`
	Properties       map[string]Property         `json:"properties,omitempty"`
	Capabilities     map[string]DeviceCapability `json:"capabilities,omitempty"`
	Endpoints        []Endpoint                  `json:"endpoints"`
	LastSeenAt       *time.Time                  `json:"last_seen_at,omitempty"`
}

type Endpoint struct {
	ID        string `json:"id"`
	Transport string `json:"transport"`
	Address   string `json:"address,omitempty"`
}

type ManufacturerData struct {
	CompanyID uint16 `json:"company_id"`
	Data      string `json:"data"`
}

type ServiceData struct {
	UUID string `json:"uuid"`
	Data string `json:"data"`
}

type Identification struct {
	Vendor     string `json:"vendor"`
	Family     string `json:"family"`
	Model      string `json:"model,omitempty"`
	Confidence string `json:"confidence"`
}

type Property struct {
	Value      json.RawMessage `json:"value"`
	Unit       string          `json:"unit,omitempty"`
	Display    string          `json:"display,omitempty"`
	Estimated  bool            `json:"estimated,omitempty"`
	Resolution int             `json:"resolution,omitempty"`
	Verified   bool            `json:"verified,omitempty"`
	Correlated bool            `json:"correlated,omitempty"`
	Source     *Source         `json:"source,omitempty"`
}

type DeviceCapability struct {
	Status             string   `json:"status"`
	Kind               string   `json:"type,omitempty"`
	Readable           bool     `json:"readable,omitempty"`
	Writable           bool     `json:"writable,omitempty"`
	Values             []string `json:"values,omitempty"`
	Minimum            *float64 `json:"minimum,omitempty"`
	Maximum            *float64 `json:"maximum,omitempty"`
	Step               *float64 `json:"step,omitempty"`
	Reason             string   `json:"reason,omitempty"`
	RequiresConnection bool     `json:"requires_connection,omitempty"`
}

func FromDevice(d domain.Device) Device {
	out := Device{
		ID: d.ID, Name: d.Name, Paired: d.Paired, Connected: d.Connected, RSSI: d.RSSI,
		VendorID: d.VendorID, ProductID: d.ProductID, Services: d.Services, Information: d.Information,
		PossibleMatches: d.PossibleMatches, LastSeenAt: d.LastSeenAt,
	}
	if d.Endpoints != nil {
		out.Endpoints = make([]Endpoint, len(d.Endpoints))
		for i, e := range d.Endpoints {
			out.Endpoints[i] = Endpoint{ID: e.ID, Transport: string(e.Transport), Address: e.Address}
		}
	}
	for _, m := range d.ManufacturerData {
		out.ManufacturerData = append(out.ManufacturerData, ManufacturerData{CompanyID: m.CompanyID, Data: m.Data})
	}
	for _, s := range d.ServiceData {
		out.ServiceData = append(out.ServiceData, ServiceData{UUID: s.UUID, Data: s.Data})
	}
	if i := d.Identification; i != nil {
		out.Identification = &Identification{Vendor: i.Vendor, Family: i.Family, Model: i.Model, Confidence: i.Confidence}
	}
	if d.Properties != nil {
		out.Properties = make(map[string]Property, len(d.Properties))
		for name, p := range d.Properties {
			out.Properties[name] = FromProperty(p)
		}
	}
	if d.Capabilities != nil {
		out.Capabilities = make(map[string]DeviceCapability, len(d.Capabilities))
		for name, c := range d.Capabilities {
			out.Capabilities[name] = DeviceCapability{
				Status: string(c.Status), Kind: string(c.Kind), Readable: c.Readable, Writable: c.Writable,
				Values: c.Values, Minimum: c.Minimum, Maximum: c.Maximum, Step: c.Step, Reason: c.Reason,
				RequiresConnection: c.RequiresConnection,
			}
		}
	}
	return out
}

func FromDevices(devices []domain.Device) []Device {
	return mapSlice(devices, FromDevice)
}

func FromProperty(p domain.Property) Property {
	return Property{Value: EncodeValue(p.Value), Unit: p.Unit, Display: p.Display, Estimated: p.Estimated, Resolution: p.Resolution, Verified: p.Verified, Correlated: p.Correlated, Source: FromSource(p.Source)}
}

// Source is what reported a property value: "system" (the operating
// system), "gatt" (a standard GATT profile) or "driver", with the driver's
// ID.
type Source struct {
	Kind   string `json:"kind"`
	Driver string `json:"driver,omitempty"`
}

// FromSource converts a known source; an unknown one is left out.
func FromSource(s domain.Source) *Source {
	if s.IsZero() {
		return nil
	}
	return &Source{Kind: string(s.Kind), Driver: s.Driver}
}

type Capabilities struct {
	Scan       string `json:"scan"`
	Pair       string `json:"pair"`
	Unpair     string `json:"unpair"`
	Connect    string `json:"connect"`
	Disconnect string `json:"disconnect"`
	GATT       string `json:"gatt"`
}

func FromCapabilities(c domain.Capabilities) Capabilities {
	return Capabilities{Scan: string(c.Scan), Pair: string(c.Pair), Unpair: string(c.Unpair), Connect: string(c.Connect), Disconnect: string(c.Disconnect), GATT: string(c.GATT)}
}

type Adapter struct {
	ID           string `json:"id"`
	Name         string `json:"name,omitempty"`
	Address      string `json:"address,omitempty"`
	Powered      *bool  `json:"powered,omitempty"`
	Discoverable *bool  `json:"discoverable,omitempty"`
	Pairable     *bool  `json:"pairable,omitempty"`
	Default      bool   `json:"default"`
}

func FromAdapter(a domain.Adapter) Adapter {
	return Adapter{ID: a.ID, Name: a.Name, Address: a.Address, Powered: a.Powered, Discoverable: a.Discoverable, Pairable: a.Pairable, Default: a.Default}
}

func FromAdapters(adapters []domain.Adapter) []Adapter {
	return mapSlice(adapters, FromAdapter)
}

// Error is a failure, in a response or on stderr.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	Details   any    `json:"details,omitempty"`
}

type Match struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
}

type AmbiguityDetails struct {
	Query   string  `json:"query"`
	Matches []Match `json:"matches"`
}

// FromError returns err as an Error, or nil for a nil error.
func FromError(err error) *Error {
	e := domain.AsError(err)
	if e == nil {
		return nil
	}
	out := &Error{Code: string(e.Code), Message: e.Message, Retryable: e.Retryable, Details: e.Details}
	if details, ok := e.Details.(domain.AmbiguityDetails); ok {
		ambiguity := AmbiguityDetails{Query: details.Query}
		for _, m := range details.Matches {
			ambiguity.Matches = append(ambiguity.Matches, Match{ID: m.ID, Name: m.Name, Paired: m.Paired, Connected: m.Connected})
		}
		out.Details = ambiguity
	}
	return out
}

// PropertyResult is the result of get, set, and watch.
type PropertyResult struct {
	Event      string          `json:"event,omitempty"`
	DeviceID   string          `json:"device_id"`
	Property   string          `json:"property"`
	Value      json.RawMessage `json:"value"`
	Unit       string          `json:"unit,omitempty"`
	Estimated  bool            `json:"estimated"`
	Resolution int             `json:"resolution,omitempty"`
	// Verified is set only by set: whether the driver read the value back
	// from the device after writing it.
	Verified   *bool   `json:"verified,omitempty"`
	Correlated bool    `json:"correlated,omitempty"`
	Source     *Source `json:"source,omitempty"`
}

func FromPropertyValue(v app.PropertyValue) PropertyResult {
	return PropertyResult{DeviceID: v.DeviceID, Property: v.Name, Value: EncodeValue(v.Value), Unit: v.Unit, Estimated: v.Estimated, Resolution: v.Resolution, Correlated: v.Correlated, Source: FromSource(v.Source)}
}

// FromSetProperty is the result of set, which says whether the value was
// verified.
func FromSetProperty(v app.PropertyValue) PropertyResult {
	result := FromPropertyValue(v)
	verified := v.Verified
	result.Verified = &verified
	return result
}

func FromPropertyEvent(e app.PropertyEvent) PropertyResult {
	result := FromPropertyValue(e.PropertyValue)
	result.Event = e.Event
	return result
}

// PropertyEntry is one device's result in get --all.
type PropertyEntry struct {
	DeviceID   string          `json:"device_id"`
	Name       string          `json:"name"`
	Property   string          `json:"property"`
	Value      json.RawMessage `json:"value,omitempty"`
	Unit       string          `json:"unit,omitempty"`
	Estimated  bool            `json:"estimated,omitempty"`
	Resolution int             `json:"resolution,omitempty"`
	Correlated bool            `json:"correlated,omitempty"`
	Source     *Source         `json:"source,omitempty"`
	Error      *Error          `json:"error,omitempty"`
}

func FromPropertyOutcomes(outcomes []app.PropertyOutcome) []PropertyEntry {
	out := make([]PropertyEntry, len(outcomes))
	for i, o := range outcomes {
		entry := PropertyEntry{DeviceID: o.DeviceID, Name: o.DeviceName, Property: o.Name}
		if o.Err != nil {
			entry.Error = FromError(o.Err)
		} else {
			entry.Value, entry.Unit, entry.Estimated, entry.Resolution = EncodeValue(o.Property.Value), o.Property.Unit, o.Property.Estimated, o.Property.Resolution
			entry.Correlated, entry.Source = o.Property.Correlated, FromSource(o.Property.Source)
		}
		out[i] = entry
	}
	return out
}

// Mutation is the result of pair, unpair, connect, and disconnect.
type Mutation struct {
	DeviceID  string `json:"device_id"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	Changed   bool   `json:"changed"`
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
}

func FromMutation(m app.Mutation) Mutation {
	return Mutation{DeviceID: m.DeviceID, Name: m.Name, Action: m.Action, Changed: m.Changed, Paired: m.Paired, Connected: m.Connected}
}

type GATTService struct {
	UUID string `json:"uuid"`
}

type GATTCharacteristic struct {
	ServiceUUID string `json:"service_uuid"`
	UUID        string `json:"uuid"`
}

type GATTDescriptor struct {
	ServiceUUID        string `json:"service_uuid"`
	CharacteristicUUID string `json:"characteristic_uuid"`
	UUID               string `json:"uuid"`
}

func FromGATTServices(services []domain.GATTService) []GATTService {
	return mapSlice(services, func(s domain.GATTService) GATTService { return GATTService{UUID: s.UUID} })
}

func FromGATTCharacteristics(characteristics []domain.GATTCharacteristic) []GATTCharacteristic {
	return mapSlice(characteristics, func(c domain.GATTCharacteristic) GATTCharacteristic {
		return GATTCharacteristic{ServiceUUID: c.ServiceUUID, UUID: c.UUID}
	})
}

func FromGATTDescriptors(descriptors []domain.GATTDescriptor) []GATTDescriptor {
	return mapSlice(descriptors, func(d domain.GATTDescriptor) GATTDescriptor {
		return GATTDescriptor{ServiceUUID: d.ServiceUUID, CharacteristicUUID: d.CharacteristicUUID, UUID: d.UUID}
	})
}

// GATTValue is a characteristic or descriptor value in hexadecimal; a
// watch adds an event.
type GATTValue struct {
	Event          string `json:"event,omitempty"`
	DeviceID       string `json:"device_id"`
	Characteristic string `json:"characteristic"`
	Descriptor     string `json:"descriptor,omitempty"`
	Value          string `json:"value"`
}

func FromGATTValue(v app.GATTValue) GATTValue {
	return GATTValue{DeviceID: v.DeviceID, Characteristic: v.Characteristic, Descriptor: v.Descriptor, Value: hex.EncodeToString(v.Value)}
}

// FromGATTNotification is a value a watched characteristic notified.
func FromGATTNotification(v app.GATTValue) GATTValue {
	out := FromGATTValue(v)
	out.Event = "notification"
	return out
}

type GATTWrite struct {
	DeviceID       string `json:"device_id"`
	Characteristic string `json:"characteristic"`
	Descriptor     string `json:"descriptor,omitempty"`
	Bytes          int    `json:"bytes"`
	WithResponse   bool   `json:"with_response"`
}

func FromGATTWrite(w app.GATTWrite) GATTWrite {
	return GATTWrite{DeviceID: w.DeviceID, Characteristic: w.Characteristic, Descriptor: w.Descriptor, Bytes: w.Bytes, WithResponse: w.WithResponse}
}

type GATTMTU struct {
	DeviceID string `json:"device_id"`
	MTU      int    `json:"mtu"`
}

func FromGATTMTU(m app.GATTMTU) GATTMTU { return GATTMTU{DeviceID: m.DeviceID, MTU: m.MTU} }

// Driver is an installed driver's manifest.
type Driver struct {
	Protocol    int          `json:"protocol"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Permissions []string     `json:"permissions,omitempty"`
	Match       *DriverMatch `json:"match,omitempty"`
}

type DriverMatch struct {
	CompanyIDs   []uint16 `json:"company_ids,omitempty"`
	ServiceUUIDs []string `json:"service_uuids,omitempty"`
	NameContains []string `json:"name_contains,omitempty"`
}

func FromDriver(d domain.Driver) Driver {
	out := Driver{Protocol: d.Protocol, ID: d.ID, Name: d.Name, Version: d.Version, Permissions: d.Permissions}
	if m := d.Match; m != nil {
		out.Match = &DriverMatch{CompanyIDs: m.CompanyIDs, ServiceUUIDs: m.ServiceUUIDs, NameContains: m.NameContains}
	}
	return out
}

func FromDrivers(drivers []domain.Driver) []Driver {
	return mapSlice(drivers, FromDriver)
}

// DriverAction is the result of driver remove, export-state, and
// import-state.
type DriverAction struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	File   string `json:"file,omitempty"`
}

type DriverCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail,omitempty"`
}

func FromDriverChecks(checks []domain.DriverCheck) []DriverCheck {
	return mapSlice(checks, func(c domain.DriverCheck) DriverCheck {
		return DriverCheck{Name: c.Name, Passed: c.Passed, Detail: c.Detail}
	})
}

// DeviceEvent is an event of a device subscription.
type DeviceEvent struct {
	Event   string   `json:"event"`
	Device  *Device  `json:"device,omitempty"`
	Devices []Device `json:"devices,omitempty"`
}

// FromDeviceEvent returns the event as JSON: a DeviceEvent, or a warning.
func FromDeviceEvent(e app.DeviceEvent) any {
	if e.Warning != "" {
		return Warning(e.Warning)
	}
	out := DeviceEvent{Event: e.Event}
	if e.Device != nil {
		d := FromDevice(*e.Device)
		out.Device = &d
	}
	if e.Devices != nil {
		out.Devices = FromDevices(e.Devices)
	}
	return out
}

// Warning is a warning sent as a subscription event.
func Warning(message string) map[string]string { return map[string]string{"warning": message} }

type Version struct {
	Version string `json:"version"`
}

type Help struct {
	Text string `json:"help"`
}

// mapSlice converts each item, keeping a nil slice nil.
func mapSlice[T, U any](items []T, convert func(T) U) []U {
	if items == nil {
		return nil
	}
	out := make([]U, len(items))
	for i, item := range items {
		out[i] = convert(item)
	}
	return out
}

// Battery is the battery property's value. A device with one battery sets
// level; one with independently reported parts sets left, right and case.
type Battery struct {
	Level    *int         `json:"level,omitempty"`
	Charging bool         `json:"charging,omitempty"`
	Status   string       `json:"status,omitempty"`
	Left     *BatteryPart `json:"left,omitempty"`
	Right    *BatteryPart `json:"right,omitempty"`
	Case     *BatteryPart `json:"case,omitempty"`
}

type BatteryPart struct {
	Level    int    `json:"level"`
	Charging bool   `json:"charging,omitempty"`
	Status   string `json:"status,omitempty"`
}

// EncodeValue spells a property value as JSON. The zero Value is null.
func EncodeValue(v domain.Value) json.RawMessage {
	var out any = v.Any()
	if battery, ok := v.Battery(); ok {
		part := func(p *domain.BatteryPart) *BatteryPart {
			if p == nil {
				return nil
			}
			return &BatteryPart{Level: p.Level, Charging: p.Charging, Status: p.Status}
		}
		out = Battery{Level: battery.Level, Charging: battery.Charging, Status: battery.Status, Left: part(battery.Left), Right: part(battery.Right), Case: part(battery.Case)}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return json.RawMessage("null")
	}
	return raw
}
