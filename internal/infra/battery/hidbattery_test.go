package battery

import (
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestApplyCorrelatesAddressWithoutUsingName(t *testing.T) {
	devices := []domain.Device{
		{ID: "trackpad", Name: "Vlad’s Magic Trackpad", Endpoints: []domain.Endpoint{{Address: "02-ab-cd-ef-01-01"}}},
		{ID: "same-name", Name: "Vlad’s Magic Trackpad", Endpoints: []domain.Endpoint{{Address: "11:22:33:44:55:66"}}},
	}
	apply(devices, []Observation{{Address: "02:AB:CD:EF:01:01", Percentage: 90}})
	if got := devices[0].Properties["battery"].Value; !got.Equal(domain.BatteryValue(domain.SingleBattery(90))) {
		t.Fatalf("battery=%v", got)
	}
	if _, guessed := devices[1].Properties["battery"]; guessed {
		t.Fatal("battery was correlated by display name")
	}
}

func TestApplyReportsIndependentParts(t *testing.T) {
	left, right := 80, 75
	devices := []domain.Device{{Endpoints: []domain.Endpoint{{Address: "00:11:22:33:44:55"}}}}
	apply(devices, []Observation{{Address: "00-11-22-33-44-55", Left: &left, Right: &right}})
	battery := devices[0].Properties["battery"]
	if got := battery.Value; !got.Equal(domain.BatteryValue(domain.Battery{Left: &domain.BatteryPart{Level: 80}, Right: &domain.BatteryPart{Level: 75}})) {
		t.Fatalf("battery=%v", got)
	}
	if battery.Display != "left 80% · right 75%" {
		t.Fatalf("display=%q", battery.Display)
	}
}

func TestApplyRejectsAnOutOfRangePart(t *testing.T) {
	left, broken := 80, 101
	devices := []domain.Device{{Endpoints: []domain.Endpoint{{Address: "00:11:22:33:44:55"}}}}
	apply(devices, []Observation{{Address: "00:11:22:33:44:55", Left: &left, Case: &broken}})
	if _, exists := devices[0].Properties["battery"]; exists {
		t.Fatal("an out-of-range case level was applied")
	}
}

func TestApplyPreservesExistingBatteryAndRejectsAmbiguity(t *testing.T) {
	devices := []domain.Device{{Endpoints: []domain.Endpoint{{Address: "00:11:22:33:44:55"}}, Properties: map[string]domain.Property{"battery": domain.SingleBattery(75).Property()}}, {Endpoints: []domain.Endpoint{{Address: "AA:BB:CC:DD:EE:FF"}}}}
	observations := []Observation{{Address: "00:11:22:33:44:55", Percentage: 90}, {Address: "AA:BB:CC:DD:EE:FF", Percentage: 10}, {Address: "aa-bb-cc-dd-ee-ff", Percentage: 20}}
	apply(devices, observations)
	if got := devices[0].Properties["battery"].Value; !got.Equal(domain.BatteryValue(domain.SingleBattery(75))) {
		t.Fatalf("existing battery overwritten with %v", got)
	}
	if _, exists := devices[1].Properties["battery"]; exists {
		t.Fatal("ambiguous observation was applied")
	}
}

func apply(devices []domain.Device, observations []Observation) {
	domain.AttachBatteries(devices, Readings(observations))
}
