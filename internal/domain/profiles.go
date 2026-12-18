package domain

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// The standard GATT profiles Betty reads itself. Characteristics are
// 16-bit UUIDs, as GATT.ReadService keys them.
const (
	// BatteryLevelCharacteristic holds a battery percentage in one byte.
	BatteryLevelCharacteristic = "2a19"
	// DeviceInformationService describes the device: its maker, model and
	// firmware.
	DeviceInformationService = "180a"
)

// ParseBatteryLevel decodes a Battery Level characteristic.
func ParseBatteryLevel(raw []byte) (Battery, bool) {
	if len(raw) != 1 || raw[0] > 100 {
		return Battery{}, false
	}
	return SingleBattery(int(raw[0])), true
}

// deviceInformationFields names the Device Information Service
// characteristics Betty reads, by 16-bit UUID.
var deviceInformationFields = map[string]string{
	"2a29": "manufacturer",
	"2a24": "model",
	"2a25": "serial_number",
	"2a27": "hardware_revision",
	"2a26": "firmware_version",
	"2a28": "software_revision",
	"2a23": "system_id",
	"2a50": "pnp_id",
	"2a2a": "regulatory_certification",
}

// DeviceInformationField maps a property to its field in the Device
// Information Service, or returns "" for other properties.
func DeviceInformationField(property string) string {
	if property == "firmware_revision" { // the characteristic's own name
		return "firmware_version"
	}
	for _, field := range deviceInformationFields {
		if field == property {
			return field
		}
	}
	return ""
}

// DecodeDeviceInformation decodes the characteristics of a Device
// Information Service, keyed by 16-bit UUID, into fields by name. It skips
// characteristics it doesn't know and values it cannot decode.
func DecodeDeviceInformation(characteristics map[string][]byte) map[string]string {
	out := map[string]string{}
	for uuid, raw := range characteristics {
		if name, value, ok := deviceInformationValue(strings.ToLower(uuid), raw); ok {
			out[name] = value
		}
	}
	return out
}

// deviceInformationValue decodes one Device Information characteristic.
// Text fields are UTF-8; System ID and regulatory data are reported as hex;
// PnP ID as "source:vendor:product:version", where source is "bluetooth" or
// "usb" and the rest are four hex digits each.
func deviceInformationValue(short string, raw []byte) (name, value string, ok bool) {
	name, ok = deviceInformationFields[short]
	if !ok {
		return "", "", false
	}
	switch short {
	case "2a23", "2a2a":
		if len(raw) == 0 {
			return "", "", false
		}
		return name, hex.EncodeToString(raw), true
	case "2a50":
		if len(raw) != 7 {
			return "", "", false
		}
		source := map[byte]string{1: "bluetooth", 2: "usb"}[raw[0]]
		if source == "" {
			return "", "", false
		}
		le := func(i int) uint16 { return uint16(raw[i]) | uint16(raw[i+1])<<8 }
		return name, fmt.Sprintf("%s:%04x:%04x:%04x", source, le(1), le(3), le(5)), true
	}
	text := strings.TrimRight(string(raw), "\x00")
	return name, text, text != ""
}
