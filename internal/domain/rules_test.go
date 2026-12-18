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
