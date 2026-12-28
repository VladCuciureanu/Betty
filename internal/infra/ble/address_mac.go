//go:build linux || windows

package ble

import (
	"tinygo.org/x/bluetooth"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// parseAddress parses a BLE MAC address and returns it with its canonical
// spelling, AA:BB:CC:DD:EE:FF. tinygo's Address.Set silently keeps the zero
// address on malformed input, so callers must validate here first.
func parseAddress(value string) (bluetooth.Address, string, bool) {
	parsed, ok := domain.ParseAddress(value)
	if !ok {
		return bluetooth.Address{}, "", false
	}
	canonical := parsed.String()
	mac, err := bluetooth.ParseMAC(canonical)
	if err != nil {
		return bluetooth.Address{}, "", false
	}
	return bluetooth.Address{MACAddress: bluetooth.MACAddress{MAC: mac}}, canonical, true
}
