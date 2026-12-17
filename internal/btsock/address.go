// Package btsock holds what Betty's Classic transports share: Bluetooth
// address parsing and, on Linux, socket channels and their I/O.
package btsock

import (
	"strings"

	"github.com/vladcuciureanu/betty/internal/btaddr"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// ParseAddress reads the Bluetooth address in a device ID, after stripping
// prefix, as six bytes in display order. Colons or dashes may separate the
// bytes, or nothing at all.
func ParseAddress(deviceID, prefix string) ([6]byte, error) {
	value := strings.TrimPrefix(deviceID, prefix)
	address, ok := btaddr.Parse(value)
	if !ok {
		if len(strings.NewReplacer(":", "", "-", "").Replace(value)) != 12 {
			return [6]byte{}, domain.NewError(domain.CodeUsage, "device %q has no Classic Bluetooth address", deviceID)
		}
		return [6]byte{}, domain.NewError(domain.CodeUsage, "device %q has an invalid Bluetooth address", deviceID)
	}
	return address, nil
}

// Uint64 returns an address in display order as the 48-bit integer Windows
// uses.
func Uint64(address [6]byte) uint64 {
	var out uint64
	for _, b := range address {
		out = out<<8 | uint64(b)
	}
	return out
}
