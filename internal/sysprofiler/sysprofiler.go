// Package sysprofiler reads the Bluetooth report of macOS's system_profiler.
//
// system_profiler is a public Apple tool that reads Bluetooth through an
// entitlement only Apple's own software holds, so it knows things IOBluetooth
// no longer tells other programs, such as the battery of an AirPods case and
// each device's vendor and product ID. Its JSON output is not documented, so
// everything here is best effort: a field that can't be read is left unset,
// and callers keep their own sources as the authority.
//
// Serial numbers in the report are never read.
package sysprofiler

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/vladcuciureanu/betty/internal/resolver"
)

// Report is what system_profiler knows about paired Bluetooth devices.
type Report struct {
	Devices []Device
}

// Device is one paired device. Unknown values are nil or empty.
type Device struct {
	// Address is the Classic address, upper-case and colon-separated.
	Address   string
	Name      string
	Connected bool
	// VendorID and ProductID come from the device's Device ID record. The
	// vendor ID may be a Bluetooth SIG company ID or a USB vendor ID; the
	// report doesn't say which.
	VendorID  *uint16
	ProductID *uint16
	// MinorType is the device's kind, such as "Headphones" or "Keyboard".
	MinorType string
	Firmware  string
	RSSI      *int16
	Battery   Battery
}

// Battery holds levels in percent. Main is a single battery; Left, Right and
// Case are the parts of earbuds.
type Battery struct {
	Main, Left, Right, Case *int
}

// Find returns the device with address, in any common spelling.
func (r Report) Find(address string) (Device, bool) {
	address = resolver.NormalizeAddress(address)
	if address == "" {
		return Device{}, false
	}
	for _, d := range r.Devices {
		if d.Address == address {
			return d, true
		}
	}
	return Device{}, false
}

// Parse reads the output of `system_profiler SPBluetoothDataType -json`.
// Entries without a valid address are skipped.
func Parse(data []byte) (Report, error) {
	var raw struct {
		Bluetooth []struct {
			Connected    []map[string]map[string]any `json:"device_connected"`
			NotConnected []map[string]map[string]any `json:"device_not_connected"`
		} `json:"SPBluetoothDataType"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Report{}, err
	}
	var report Report
	for _, section := range raw.Bluetooth {
		for _, group := range []struct {
			entries   []map[string]map[string]any
			connected bool
		}{{section.Connected, true}, {section.NotConnected, false}} {
			for _, entry := range group.entries {
				for name, props := range entry {
					if d, ok := parseDevice(name, props, group.connected); ok {
						report.Devices = append(report.Devices, d)
					}
				}
			}
		}
	}
	return report, nil
}

func parseDevice(name string, props map[string]any, connected bool) (Device, bool) {
	address := resolver.NormalizeAddress(text(props["device_address"]))
	if address == "" {
		return Device{}, false
	}
	return Device{
		Address:   address,
		Name:      name,
		Connected: connected,
		VendorID:  hexID(props["device_vendorID"]),
		ProductID: hexID(props["device_productID"]),
		MinorType: text(props["device_minorType"]),
		Firmware:  text(props["device_firmwareVersion"]),
		RSSI:      rssi(props["device_rssi"]),
		Battery: Battery{
			Main:  percent(props["device_batteryLevelMain"]),
			Left:  percent(props["device_batteryLevelLeft"]),
			Right: percent(props["device_batteryLevelRight"]),
			Case:  percent(props["device_batteryLevelCase"]),
		},
	}, true
}

func text(value any) string {
	s, _ := value.(string)
	return strings.TrimSpace(s)
}

// hexID reads an ID such as "0x004C" or "0x004C (Apple)".
func hexID(value any) *uint16 {
	s, _, _ := strings.Cut(text(value), " ")
	digits, ok := strings.CutPrefix(strings.ToLower(s), "0x")
	if !ok {
		return nil
	}
	id, err := strconv.ParseUint(digits, 16, 16)
	if err != nil {
		return nil
	}
	v := uint16(id)
	return &v
}

// percent reads a level such as "37%".
func percent(value any) *int {
	level, err := strconv.Atoi(strings.TrimSuffix(text(value), "%"))
	if err != nil || level < 0 || level > 100 {
		return nil
	}
	return &level
}

// rssi reads a signal strength such as "-47", in dBm.
func rssi(value any) *int16 {
	v, err := strconv.ParseInt(text(value), 10, 16)
	if err != nil || v >= 0 || v < -127 {
		return nil
	}
	r := int16(v)
	return &r
}
