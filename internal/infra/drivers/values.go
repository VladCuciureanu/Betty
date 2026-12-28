package drivers

import (
	"bytes"
	"encoding/json"
	"math"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// The driver protocol carries property values as JSON. These functions
// translate them to and from domain values at the edge.

// domainEnrichments converts what driver driverID reports to domain
// enrichments, whose properties name the driver as their source.
func domainEnrichments(driverID string, enrichments map[string]protocol.Enrichment) map[string]domain.Enrichment {
	out := make(map[string]domain.Enrichment, len(enrichments))
	for id, e := range enrichments {
		converted := domain.Enrichment{PossibleMatches: e.PossibleMatches, Warnings: e.Warnings}
		if e.Identification != nil {
			converted.Identification = &domain.Identification{Vendor: e.Identification.Vendor, Family: e.Identification.Family, Model: e.Identification.Model, Confidence: e.Identification.Confidence}
		}
		if len(e.Properties) > 0 {
			converted.Properties = make(map[string]domain.Property, len(e.Properties))
			for name, p := range e.Properties {
				converted.Properties[name] = domain.Property{Value: decodeValue(name, p.Value), Unit: p.Unit, Display: p.Display, Estimated: p.Estimated, Resolution: p.Resolution, Verified: p.Verified, Correlated: p.Correlated, Source: domain.DriverSource(driverID)}
			}
		}
		if len(e.Capabilities) > 0 {
			converted.Capabilities = domainCapabilities(e.Capabilities)
		}
		out[id] = converted
	}
	return out
}

func domainCapabilities(capabilities map[string]protocol.Capability) map[string]domain.DeviceCapability {
	out := map[string]domain.DeviceCapability{}
	for name, capability := range capabilities {
		out[name] = domain.DeviceCapability{Status: domain.CapabilityStatus(capability.Status), Kind: domain.ValueKind(capability.Kind), Readable: capability.Readable, Writable: capability.Writable, Values: capability.Values, Minimum: capability.Minimum, Maximum: capability.Maximum, Step: capability.Step, Reason: capability.Reason, RequiresConnection: capability.RequiresConnection}
	}
	return out
}

// decodeValue converts a driver's JSON value for property name. A battery
// becomes a domain battery, whether the driver sent a bare percentage or
// the object form; anything else becomes the value it spells. A value that
// is not valid JSON becomes the zero Value, which reads report as invalid.
func decodeValue(name string, raw json.RawMessage) domain.Value {
	if name == protocol.PropertyBattery {
		if battery, ok := decodeBattery(raw); ok {
			return domain.BatteryValue(battery)
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var tree any
	if decoder.Decode(&tree) != nil || decoder.More() {
		return domain.Value{}
	}
	value, err := domain.StructuredValue(plain(tree))
	if err != nil {
		return domain.Value{}
	}
	return value
}

func decodeBattery(raw json.RawMessage) (domain.Battery, bool) {
	var level int
	if json.Unmarshal(raw, &level) == nil {
		battery := domain.SingleBattery(level)
		return battery, battery.Valid()
	}
	var wire protocol.BatteryValue
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&wire) != nil {
		return domain.Battery{}, false
	}
	part := func(c *protocol.BatteryComponent) *domain.BatteryPart {
		if c == nil {
			return nil
		}
		return &domain.BatteryPart{Level: c.Level, Charging: c.Charging, Status: c.Status}
	}
	battery := domain.Battery{Level: wire.Level, Charging: wire.Charging, Status: wire.Status, Left: part(wire.Left), Right: part(wire.Right), Case: part(wire.Case)}
	return battery, battery.Valid()
}

// plain turns JSON numbers into int64 or float64, so the tree holds only
// what domain.StructuredValue accepts.
func plain(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if integer, err := typed.Int64(); err == nil {
			return integer
		}
		number, err := typed.Float64()
		if err != nil || math.IsInf(number, 0) {
			return typed.String()
		}
		return number
	case []any:
		for i := range typed {
			typed[i] = plain(typed[i])
		}
	case map[string]any:
		for key := range typed {
			typed[key] = plain(typed[key])
		}
	}
	return value
}

// encodeValue spells a domain value as the driver protocol's JSON.
func encodeValue(value domain.Value) (json.RawMessage, error) {
	if battery, ok := value.Battery(); ok {
		part := func(p *domain.BatteryPart) *protocol.BatteryComponent {
			if p == nil {
				return nil
			}
			return &protocol.BatteryComponent{Level: p.Level, Charging: p.Charging, Status: p.Status}
		}
		return json.Marshal(protocol.BatteryValue{Level: battery.Level, Charging: battery.Charging, Status: battery.Status, Left: part(battery.Left), Right: part(battery.Right), Case: part(battery.Case)})
	}
	return json.Marshal(value.Any())
}
