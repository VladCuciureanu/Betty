// Package btaddr parses 48-bit Bluetooth device addresses. It is the one
// place Betty decides what an address looks like, so every part of it
// accepts the same spellings.
package btaddr

import (
	"encoding/hex"
	"strings"
)

// Address is a Bluetooth device address in display order: the first byte
// is the one written first, as in AA:BB:CC:DD:EE:FF.
type Address [6]byte

// Parse reads an address written as six hexadecimal bytes separated by
// colons, by hyphens, or by nothing, in either case and with surrounding
// space. A separator, when used, must come between every pair of bytes.
func Parse(value string) (Address, bool) {
	var out Address
	value = strings.TrimSpace(value)
	switch len(value) {
	case 12:
	case 17:
		sep := value[2]
		if sep != ':' && sep != '-' {
			return out, false
		}
		for i := 2; i < len(value); i += 3 {
			if value[i] != sep {
				return out, false
			}
		}
		value = strings.ReplaceAll(value, string(sep), "")
	default:
		return out, false
	}
	if len(value) != 12 { // a separator where a digit belongs
		return out, false
	}
	if _, err := hex.Decode(out[:], []byte(value)); err != nil {
		return Address{}, false
	}
	return out, true
}

// String returns the address in upper case, colon-separated.
func (a Address) String() string {
	const digits = "0123456789ABCDEF"
	b := make([]byte, 0, 17)
	for i, v := range a {
		if i > 0 {
			b = append(b, ':')
		}
		b = append(b, digits[v>>4], digits[v&0x0f])
	}
	return string(b)
}
