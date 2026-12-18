package domain

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

// ParseInput converts a value given as text, as on a command line, to the
// JSON value of the capability name, checking it against the capability's
// accepted values or range.
func (c DeviceCapability) ParseInput(name, input string) (json.RawMessage, error) {
	if len(c.Values) > 0 && !slices.Contains(c.Values, input) {
		return nil, NewError(CodeUsage, "invalid %s value %q; accepted values: %s", name, input, strings.Join(c.Values, ", "))
	}
	var value any = input
	switch c.Kind {
	case KindInteger:
		parsed, err := strconv.ParseInt(input, 10, 64)
		if err != nil {
			return nil, NewError(CodeUsage, "%s requires an integer", name)
		}
		if err := c.checkRange(name, float64(parsed)); err != nil {
			return nil, err
		}
		value = parsed
	case KindNumber:
		parsed, err := strconv.ParseFloat(input, 64)
		if err != nil {
			return nil, NewError(CodeUsage, "%s requires a number", name)
		}
		if err := c.checkRange(name, parsed); err != nil {
			return nil, err
		}
		value = parsed
	}
	return json.Marshal(value)
}

func (c DeviceCapability) checkRange(name string, value float64) error {
	if c.Minimum != nil && value < *c.Minimum {
		return NewError(CodeUsage, "%s must be at least %v", name, *c.Minimum)
	}
	if c.Maximum != nil && value > *c.Maximum {
		return NewError(CodeUsage, "%s must be at most %v", name, *c.Maximum)
	}
	if c.Step != nil && *c.Step > 0 {
		base := 0.0
		if c.Minimum != nil {
			base = *c.Minimum
		}
		steps := (value - base) / *c.Step
		if math.Abs(steps-math.Round(steps)) > 1e-9 {
			return NewError(CodeUsage, "%s must use increments of %v", name, *c.Step)
		}
	}
	return nil
}

// DeviceInformationField maps a property to its field in the standard
// Device Information Service, or returns "" for other properties.
func DeviceInformationField(property string) string {
	switch property {
	case "manufacturer", "model", "serial_number", "hardware_revision", "software_revision",
		"firmware_version", "system_id", "pnp_id", "regulatory_certification":
		return property
	case "firmware_revision": // the characteristic's own name
		return "firmware_version"
	default:
		return ""
	}
}
