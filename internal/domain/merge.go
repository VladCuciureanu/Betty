package domain

import "slices"

// MergeDevices combines device lists, in order. Two entries are the same
// device when they share an ID or a 48-bit Bluetooth address on any
// endpoint: a dual-mode device advertises over BLE with the same public
// address it uses for Classic, so the OS entry and the BLE entry are one
// device. Names are never used as identity. The result is never nil.
func MergeDevices(sources ...[]Device) []Device {
	merged := []Device{}
	for _, source := range sources {
		for _, candidate := range source {
			i := slices.IndexFunc(merged, func(d Device) bool { return sameDevice(d, candidate) })
			if i < 0 {
				merged = append(merged, candidate)
				continue
			}
			mergeInto(&merged[i], candidate)
		}
	}
	return merged
}

func sameDevice(a, b Device) bool {
	if a.ID == b.ID {
		return true
	}
	for _, left := range a.Endpoints {
		address := NormalizeAddress(left.Address)
		if address == "" {
			continue
		}
		for _, right := range b.Endpoints {
			if NormalizeAddress(right.Address) == address {
				return true
			}
		}
	}
	return false
}

// mergeInto adds what candidate knows to d. The first source's ID and name
// win, except that a real name replaces one that is only an address.
func mergeInto(d *Device, candidate Device) {
	for _, endpoint := range candidate.Endpoints {
		if !slices.ContainsFunc(d.Endpoints, func(e Endpoint) bool { return sameEndpoint(e, endpoint) }) {
			d.Endpoints = append(d.Endpoints, endpoint)
		}
	}
	if (d.Name == "" || NormalizeAddress(d.Name) != "") && candidate.Name != "" && NormalizeAddress(candidate.Name) == "" {
		d.Name = candidate.Name
	}
	for _, service := range candidate.Services {
		if !slices.Contains(d.Services, service) {
			d.Services = append(d.Services, service)
		}
	}
	if candidate.RSSI != nil {
		d.RSSI = candidate.RSSI
	}
	if d.VendorID == nil && d.ProductID == nil {
		d.VendorID, d.ProductID = candidate.VendorID, candidate.ProductID
	}
	if len(candidate.ManufacturerData) > 0 {
		d.ManufacturerData = candidate.ManufacturerData
	}
	if len(candidate.ServiceData) > 0 {
		d.ServiceData = candidate.ServiceData
	}
	if candidate.LastSeenAt != nil {
		d.LastSeenAt = candidate.LastSeenAt
	}
	d.Paired = d.Paired || candidate.Paired
	d.Connected = d.Connected || candidate.Connected
}

func sameEndpoint(a, b Endpoint) bool {
	if a.Transport != b.Transport {
		return false
	}
	if address := NormalizeAddress(a.Address); address != "" {
		return address == NormalizeAddress(b.Address)
	}
	return a.ID != "" && a.ID == b.ID
}

// FindDevice returns the device with id.
func FindDevice(devices []Device, id string) (Device, bool) {
	i := slices.IndexFunc(devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return Device{}, false
	}
	return devices[i], true
}

// BLEAddress returns the address of d's BLE endpoint, which GATT needs.
func (d Device) BLEAddress() (string, bool) {
	for _, e := range d.Endpoints {
		if e.Transport == TransportBLE && e.Address != "" {
			return e.Address, true
		}
	}
	return "", false
}

// RequireConnection refuses an operation on a capability that works only
// while the device is connected, when it isn't, with the same message
// whichever driver provides the capability.
func (d Device) RequireConnection(name, operation string) error {
	if capability, ok := d.Capabilities[name]; ok && capability.RequiresConnection && !d.Connected {
		return NewError(CodeDisconnected, "%s %s needs %s to be connected over Bluetooth", operation, name, d.Name)
	}
	return nil
}
