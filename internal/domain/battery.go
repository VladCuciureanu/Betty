package domain

import (
	"fmt"
	"strings"
)

// Battery is the value of the standard battery property. A device with one
// battery sets Level, and optionally Charging and Status. A device with
// independently reported parts sets Left, Right and Case instead. Unknown
// parts are nil, never 0%.
type Battery struct {
	Level    *int
	Charging bool
	Status   string
	Left     *BatteryPart
	Right    *BatteryPart
	Case     *BatteryPart
}

// BatteryPart is one independently reported battery, such as an earbud's.
type BatteryPart struct {
	Level    int
	Charging bool
	Status   string
}

// SingleBattery is the battery of a device with one battery.
func SingleBattery(level int) Battery { return Battery{Level: &level} }

// Valid reports whether every level is a percentage.
func (b Battery) Valid() bool {
	valid := func(level int) bool { return level >= 0 && level <= 100 }
	if b.Level != nil && !valid(*b.Level) {
		return false
	}
	for _, part := range []*BatteryPart{b.Left, b.Right, b.Case} {
		if part != nil && !valid(part.Level) {
			return false
		}
	}
	return b.Level != nil || b.Left != nil || b.Right != nil || b.Case != nil
}

// Display renders the battery for people, for example "80% charging" or
// "left 89% · right 88% · case 42%".
func (b Battery) Display() string {
	part := func(name string, level int, charging bool) string {
		value := fmt.Sprintf("%d%%", level)
		if name != "" {
			value = name + " " + value
		}
		if charging {
			value += " charging"
		}
		return value
	}
	var parts []string
	if b.Level != nil {
		parts = append(parts, part("", *b.Level, b.Charging))
	}
	for _, component := range []struct {
		name  string
		value *BatteryPart
	}{{"left", b.Left}, {"right", b.Right}, {"case", b.Case}} {
		if component.value != nil {
			parts = append(parts, part(component.name, component.value.Level, component.value.Charging))
		}
	}
	return strings.Join(parts, " · ")
}

// Property is the battery as a device property.
func (b Battery) Property() Property {
	return Property{Value: BatteryValue(b), Unit: "%", Display: b.Display()}
}

// BatteryCapability is the capability of a device whose battery is read.
func BatteryCapability() DeviceCapability {
	return DeviceCapability{Status: StatusAvailable, Kind: KindBattery, Readable: true}
}

// BatteryReading is a battery the OS reports for a Bluetooth address, not
// for a device: AttachBatteries correlates the two.
type BatteryReading struct {
	Address string
	Battery Battery
}

// AttachBatteries gives each device the system's reading for one of its
// endpoint addresses, unless the device's own battery property is at least
// as trustworthy (see Property.Trust). Correlation uses only exact normalized
// addresses, never names; an address with two readings, or a device whose
// endpoints have readings for different addresses, gets none.
func AttachBatteries(devices []Device, readings []BatteryReading) []Device {
	byAddress := map[string]BatteryReading{}
	ambiguous := map[string]bool{}
	for _, reading := range readings {
		address := NormalizeAddress(reading.Address)
		if address == "" || !reading.Battery.Valid() {
			continue
		}
		if _, exists := byAddress[address]; exists {
			ambiguous[address] = true
		}
		byAddress[address] = reading
	}
	for i := range devices {
		current, exists := devices[i].Properties["battery"]
		if exists && current.Trust() >= systemBattery(Battery{}).Trust() {
			continue
		}
		var reading BatteryReading
		matched := false
		for _, endpoint := range devices[i].Endpoints {
			address := NormalizeAddress(endpoint.Address)
			candidate, exists := byAddress[address]
			if !exists || ambiguous[address] {
				continue
			}
			if matched && NormalizeAddress(reading.Address) != address {
				matched = false
				break
			}
			reading, matched = candidate, true
		}
		if !matched {
			continue
		}
		if devices[i].Properties == nil {
			devices[i].Properties = map[string]Property{}
		}
		if devices[i].Capabilities == nil {
			devices[i].Capabilities = map[string]DeviceCapability{}
		}
		devices[i].Properties["battery"] = systemBattery(reading.Battery)
		devices[i].Capabilities["battery"] = BatteryCapability()
	}
	return devices
}

// systemBattery is a battery the operating system reports.
func systemBattery(b Battery) Property {
	p := b.Property()
	p.Source = Source{Kind: SourceSystem}
	return p
}
