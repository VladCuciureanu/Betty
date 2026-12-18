package domain

import (
	"fmt"
	"reflect"
)

// Value is a property's value: text, an integer, a number, a boolean, a
// battery, or a structured value a driver reported, built from
// map[string]any, []any, string, int64, float64, bool and nil. The zero
// Value holds nothing. Values carry no wire format: each adapter encodes
// them its own way.
type Value struct{ v any }

func TextValue(text string) Value        { return Value{text} }
func IntegerValue(integer int64) Value   { return Value{integer} }
func NumberValue(number float64) Value   { return Value{number} }
func BoolValue(boolean bool) Value       { return Value{boolean} }
func BatteryValue(battery Battery) Value { return Value{battery} }

// StructuredValue holds a value made of maps, slices and scalars, such as
// a property a driver defines. It refuses anything else.
func StructuredValue(value any) (Value, error) {
	if err := checkStructured(value); err != nil {
		return Value{}, err
	}
	return Value{value}, nil
}

func checkStructured(value any) error {
	switch typed := value.(type) {
	case nil, string, int64, float64, bool:
		return nil
	case []any:
		for _, item := range typed {
			if err := checkStructured(item); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, item := range typed {
			if err := checkStructured(item); err != nil {
				return err
			}
		}
		return nil
	}
	return NewError(CodeInternal, "a property value cannot hold %T", value)
}

// IsZero reports whether v holds nothing.
func (v Value) IsZero() bool { return v.v == nil }

// Any returns what v holds: one of the types Value lists, or nil.
func (v Value) Any() any { return v.v }

// Text returns v's text, if it holds text.
func (v Value) Text() (string, bool) { text, ok := v.v.(string); return text, ok }

// Battery returns v's battery, if it holds one.
func (v Value) Battery() (Battery, bool) { battery, ok := v.v.(Battery); return battery, ok }

// Equal reports whether v and other hold the same value.
func (v Value) Equal(other Value) bool { return reflect.DeepEqual(v.v, other.v) }

func (v Value) String() string { return fmt.Sprint(v.v) }
