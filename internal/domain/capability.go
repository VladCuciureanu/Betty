package domain

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// ParseInput converts a value given as text, as on a command line, to the
// value of the capability name, checking it against the capability's
// accepted values or range. Integers and numbers become numbers; every
// other kind, booleans included, stays text, as drivers expect.
func (c DeviceCapability) ParseInput(name, input string) (Value, error) {
	if len(c.Values) > 0 && !slices.Contains(c.Values, input) {
		return Value{}, NewError(CodeUsage, "invalid %s value %q; accepted values: %s", name, input, strings.Join(c.Values, ", "))
	}
	value := TextValue(input)
	switch c.Kind {
	case KindInteger:
		parsed, err := strconv.ParseInt(input, 10, 64)
		if err != nil {
			return Value{}, NewError(CodeUsage, "%s requires an integer", name)
		}
		if err := c.checkRange(name, float64(parsed)); err != nil {
			return Value{}, err
		}
		value = IntegerValue(parsed)
	case KindNumber:
		parsed, err := strconv.ParseFloat(input, 64)
		if err != nil {
			return Value{}, NewError(CodeUsage, "%s requires a number", name)
		}
		if err := c.checkRange(name, parsed); err != nil {
			return Value{}, err
		}
		value = NumberValue(parsed)
	}
	return value, nil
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
