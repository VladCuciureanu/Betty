// Package input parses the values people and apps give Betty as text, the
// same way for the command line and for bt serve.
package input

import (
	"encoding/hex"
	"strings"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// AdapterChange parses an adapter setting and its value: power or
// discoverable with on or off, or name with the new name.
func AdapterChange(setting, value string) (domain.AdapterChange, error) {
	var change domain.AdapterChange
	switch setting {
	case "power", "discoverable":
		var on bool
		switch value {
		case "on":
			on = true
		case "off":
		default:
			return change, domain.NewError(domain.CodeUsage, "the adapter setting %s takes on or off, not %q", setting, value)
		}
		if setting == "power" {
			change.Powered = &on
		} else {
			change.Discoverable = &on
		}
	case "name":
		if strings.TrimSpace(value) == "" {
			return change, domain.NewError(domain.CodeUsage, "the adapter name must not be empty")
		}
		change.Name = &value
	default:
		return change, domain.NewError(domain.CodeUsage, "unknown adapter setting %q; use power, discoverable, or name", setting)
	}
	return change, nil
}

// Hex parses a non-empty hexadecimal value, with or without a 0x prefix.
func Hex(text string) ([]byte, error) {
	value, err := hex.DecodeString(strings.TrimPrefix(text, "0x"))
	if err != nil || len(value) == 0 {
		return nil, domain.NewError(domain.CodeUsage, "%q is not a hexadecimal value", text)
	}
	return value, nil
}
