package domain

import (
	"strings"
	"testing"
)

func TestPropertyInputValidatesTypeAndRange(t *testing.T) {
	minimum, maximum, step := -10.0, 20.0, 2.0
	capability := DeviceCapability{Kind: KindInteger, Minimum: &minimum, Maximum: &maximum, Step: &step}
	for input, want := range map[string]int64{"12": 12, "-4": -4} {
		if value, err := capability.ParseInput("level", input); err != nil || !value.Equal(IntegerValue(want)) {
			t.Fatalf("%s: value=%s err=%v", input, value, err)
		}
	}
	for _, input := range []string{"21", "-12", "3", "loud"} {
		if _, err := capability.ParseInput("level", input); AsError(err).Code != CodeUsage {
			t.Fatalf("%s: err=%v", input, err)
		}
	}
	noMinimum := DeviceCapability{Kind: KindInteger, Step: &step}
	if _, err := noMinimum.ParseInput("level", "-4"); err != nil {
		t.Fatalf("a negative multiple of the step was rejected: %v", err)
	}
	enum := DeviceCapability{Kind: KindEnum, Values: []string{"off", "anc"}}
	if value, err := enum.ParseInput("noise_control", "anc"); err != nil || !value.Equal(TextValue("anc")) {
		t.Fatalf("value=%s err=%v", value, err)
	}
}

func TestMergeJoinsEndpointsThatShareAnAddress(t *testing.T) {
	devices := MergeDevices(
		[]Device{classicDevice("windows:04:E4", `55" OLED`, "04:E4:B6:1F:F5:8D")},
		[]Device{bleDevice("04:E4:B6:1F:F5:8D", `55" OLED`), bleDevice("4C:57:39:63:28:65", "4C:57:39:63:28:65")},
	)
	if len(devices) != 2 || devices[0].ID != "windows:04:E4" || len(devices[0].Endpoints) != 2 {
		t.Fatalf("devices=%+v", devices)
	}
}

func TestMergeNeverUsesTheNameAsIdentity(t *testing.T) {
	devices := MergeDevices([]Device{bleDevice("AA:AA:AA:AA:AA:AA", "Fridge")}, []Device{bleDevice("BB:BB:BB:BB:BB:BB", "Fridge")})
	if len(devices) != 2 {
		t.Fatalf("merged distinct same-name devices: %+v", devices)
	}
}

func TestMergePrefersARealNameOverAnAddress(t *testing.T) {
	devices := MergeDevices([]Device{bleDevice("AA:AA:AA:AA:AA:AA", "AA:AA:AA:AA:AA:AA")}, []Device{bleDevice("AA:AA:AA:AA:AA:AA", "Heart Rate")})
	if len(devices) != 1 || devices[0].Name != "Heart Rate" {
		t.Fatalf("devices=%+v", devices)
	}
}

func TestDeviceChangesNameEachChangeInIDOrder(t *testing.T) {
	speaker := classicDevice("os:1", "Speaker", "AA:BB:CC:DD:EE:02")
	connected := speaker
	connected.Connected, connected.Name = true, "Kitchen"
	keyboard := classicDevice("os:2", "Keyboard", "AA:BB:CC:DD:EE:03")
	mouse := classicDevice("os:3", "Mouse", "AA:BB:CC:DD:EE:04")
	events := DeviceChanges(
		map[string]Device{speaker.ID: speaker, keyboard.ID: keyboard},
		map[string]Device{connected.ID: connected, mouse.ID: mouse},
	)
	var got []string
	for _, e := range events {
		got = append(got, e.Event+" "+e.Device.ID)
	}
	want := []string{"connected os:1", "renamed os:1", "removed os:2", "added os:3"}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Fatalf("events=%v", got)
	}
}

func classicDevice(id, name, address string) Device {
	return Device{ID: id, Name: name, Paired: true, Endpoints: []Endpoint{{ID: address, Address: address, Transport: TransportOS}}}
}

func bleDevice(address, name string) Device {
	return Device{ID: "ble:" + address, Name: name, Endpoints: []Endpoint{{ID: address, Address: address, Transport: TransportBLE}}}
}

func TestEnrichmentsNameADeviceKnownOnlyByItsAddress(t *testing.T) {
	devices := []Device{
		bleDevice("AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:01"),
		bleDevice("AA:BB:CC:DD:EE:02", "Kitchen"),
	}
	identified := Enrichment{Identification: &Identification{Vendor: "Acme", Model: "Tag 2"}, Properties: map[string]Property{"battery": SingleBattery(80).Property()}}
	devices = ApplyEnrichments(devices, map[string]Enrichment{devices[0].ID: identified, devices[1].ID: identified})
	if devices[0].Name != "Tag 2" || devices[1].Name != "Kitchen" {
		t.Fatalf("names=%q %q", devices[0].Name, devices[1].Name)
	}
	if battery, ok := devices[1].Properties["battery"].Value.Battery(); !ok || *battery.Level != 80 {
		t.Fatalf("battery=%+v", devices[1].Properties["battery"])
	}
	identified.Identification.Model = "changed"
	if devices[0].Identification.Model != "Tag 2" {
		t.Fatal("the device shares its identification with the enrichment")
	}
}

func TestStructuredValuesHoldOnlyPlainData(t *testing.T) {
	if _, err := StructuredValue(map[string]any{"modes": []any{"a", 1.5, int64(2), true, nil}}); err != nil {
		t.Fatal(err)
	}
	if _, err := StructuredValue(map[string]any{"bad": struct{}{}}); err == nil {
		t.Fatal("accepted a struct")
	}
}

func TestAnEstimateNeverHidesAnExactReading(t *testing.T) {
	exact := Battery{Left: &BatteryPart{Level: 100}, Right: &BatteryPart{Level: 99}, Case: &BatteryPart{Level: 28}}
	device := bleDevice("02:AB:CD:EF:00:01", "AirPods")
	device = AttachBatteries([]Device{device}, []BatteryReading{{Address: "02:AB:CD:EF:00:01", Battery: exact}})[0]
	estimate := Battery{Left: &BatteryPart{Level: 100}, Right: &BatteryPart{Level: 90}}.Property()
	estimate.Estimated, estimate.Resolution, estimate.Correlated, estimate.Source = true, 10, true, DriverSource("official/apple-audio")
	device = ApplyEnrichments([]Device{device}, map[string]Enrichment{device.ID: {Properties: map[string]Property{"battery": estimate}}})[0]
	battery := device.Properties["battery"]
	if !battery.Value.Equal(BatteryValue(exact)) || battery.Source.Kind != SourceSystem {
		t.Fatalf("battery=%+v", battery)
	}
}

func TestAReadingAsGoodAsTheCurrentOneReplacesIt(t *testing.T) {
	device := AttachBatteries([]Device{bleDevice("AA:BB:CC:DD:EE:01", "Pad")}, []BatteryReading{{Address: "AA:BB:CC:DD:EE:01", Battery: SingleBattery(40)}})[0]
	fresh := SingleBattery(42).Property()
	fresh.Source = DriverSource("example/pad")
	device = ApplyEnrichments([]Device{device}, map[string]Enrichment{device.ID: {Properties: map[string]Property{"battery": fresh}}})[0]
	if device.Properties["battery"].Source != DriverSource("example/pad") {
		t.Fatalf("battery=%+v", device.Properties["battery"])
	}
}

func TestTheSystemReplacesOnlyALessTrustworthyBattery(t *testing.T) {
	estimate := SingleBattery(50).Property()
	estimate.Estimated = true
	exact := SingleBattery(70).Property()
	for _, test := range []struct {
		current  Property
		replaced bool
	}{{estimate, true}, {exact, false}} {
		device := bleDevice("AA:BB:CC:DD:EE:01", "Pad")
		device.Properties = map[string]Property{"battery": test.current}
		device = AttachBatteries([]Device{device}, []BatteryReading{{Address: "AA:BB:CC:DD:EE:01", Battery: SingleBattery(60)}})[0]
		if replaced := device.Properties["battery"].Source.Kind == SourceSystem; replaced != test.replaced {
			t.Errorf("current %+v: replaced=%t", test.current, replaced)
		}
	}
}

func TestTrustPutsTheRightDeviceBeforePrecision(t *testing.T) {
	correlated := Property{Correlated: true}
	estimated := Property{Estimated: true}
	if correlated.Trust() >= estimated.Trust() || estimated.Trust() >= (Property{}).Trust() {
		t.Fatalf("correlated=%d estimated=%d exact=%d", correlated.Trust(), estimated.Trust(), Property{}.Trust())
	}
}
