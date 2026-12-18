package domain

// Enrichment is what a driver adds to one device.
type Enrichment struct {
	Identification  *Identification
	PossibleMatches []string
	Properties      map[string]Property
	Capabilities    map[string]DeviceCapability
	// Warnings are short sentences for people, such as a side effect the
	// driver had to cause.
	Warnings []string
}

// ApplyEnrichments adds each enrichment to the device with its ID. A
// device still named after its address takes the model it was identified
// as. A property a driver reports replaces the device's own of the same
// name unless it is less trustworthy (see Property.Supersedes), so a rough
// or correlated reading never hides an exact one. Capabilities a driver
// reports replace the device's; possible matches replace the device's when
// reported.
func ApplyEnrichments(devices []Device, enrichments map[string]Enrichment) []Device {
	for i := range devices {
		enrichment, ok := enrichments[devices[i].ID]
		if !ok {
			continue
		}
		if id := enrichment.Identification; id != nil {
			copied := *id
			devices[i].Identification = &copied
			if len(devices[i].Endpoints) > 0 && devices[i].Name == devices[i].Endpoints[0].Address && id.Model != "" {
				devices[i].Name = id.Model
			}
		}
		if enrichment.PossibleMatches != nil {
			devices[i].PossibleMatches = enrichment.PossibleMatches
		}
		for name, property := range enrichment.Properties {
			if devices[i].Properties == nil {
				devices[i].Properties = map[string]Property{}
			}
			if current, exists := devices[i].Properties[name]; exists && !property.Supersedes(current) {
				continue
			}
			devices[i].Properties[name] = property
		}
		for name, capability := range enrichment.Capabilities {
			if devices[i].Capabilities == nil {
				devices[i].Capabilities = map[string]DeviceCapability{}
			}
			devices[i].Capabilities[name] = capability
		}
	}
	return devices
}
