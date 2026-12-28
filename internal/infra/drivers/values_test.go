package drivers

import (
	"encoding/json"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestDriverValuesBecomeDomainValues(t *testing.T) {
	level := func(n int) domain.Value { return domain.BatteryValue(domain.SingleBattery(n)) }
	for _, test := range []struct {
		name, raw string
		want      domain.Value
	}{
		{"battery", `80`, level(80)},
		{"battery", `{"level":80}`, level(80)},
		{"battery", `{"left":{"level":90,"charging":true},"case":{"level":40}}`, domain.BatteryValue(domain.Battery{Left: &domain.BatteryPart{Level: 90, Charging: true}, Case: &domain.BatteryPart{Level: 40}})},
		{"noise_control", `"anc"`, domain.TextValue("anc")},
		{"volume", `7`, domain.IntegerValue(7)},
		{"gain", `1.5`, domain.NumberValue(1.5)},
		{"enabled", `true`, domain.BoolValue(true)},
		{"broken", `{`, domain.Value{}},
		{"battery", `120`, domain.IntegerValue(120)}, // not a percentage, so not a battery
	} {
		if got := decodeValue(test.name, json.RawMessage(test.raw)); !got.Equal(test.want) {
			t.Errorf("%s %s: %#v, want %#v", test.name, test.raw, got.Any(), test.want.Any())
		}
	}
	structured := decodeValue("modes", json.RawMessage(`{"list":["a",2,2.5]}`))
	if raw, _ := encodeValue(structured); string(raw) != `{"list":["a",2,2.5]}` {
		t.Fatalf("round trip: %s", raw)
	}
}

func TestValuesAreSentToDriversInTheirJSON(t *testing.T) {
	for value, want := range map[*domain.Value]string{
		ptr(domain.TextValue("anc")):                      `"anc"`,
		ptr(domain.IntegerValue(3)):                       `3`,
		ptr(domain.BatteryValue(domain.SingleBattery(5))): `{"level":5}`,
	} {
		if raw, err := encodeValue(*value); err != nil || string(raw) != want {
			t.Errorf("%v: %s %v", value.Any(), raw, err)
		}
	}
}

func ptr(v domain.Value) *domain.Value { return &v }
