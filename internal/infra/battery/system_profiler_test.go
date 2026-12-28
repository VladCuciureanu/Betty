package battery

import (
	"testing"

	"github.com/vladcuciureanu/betty/internal/infra/sysprofiler"
)

const profilerReport = `{"SPBluetoothDataType":[{
  "device_connected":[
    {"AirPods Pro":{"device_address":"02:AB:CD:EF:00:01","device_batteryLevelCase":"37%","device_batteryLevelLeft":"100%","device_batteryLevelRight":"100%"}},
    {"Keyboard":{"device_address":"02:AB:CD:EF:00:03","device_batteryLevelMain":"84%"}},
    {"Speaker":{"device_address":"02:AB:CD:EF:00:02"}}
  ],
  "device_not_connected":[
    {"Mouse":{"device_address":"02:AB:CD:EF:00:04","device_batteryLevelMain":"12%"}}
  ]}]}`

func level(v int) *int { return &v }

func report(t *testing.T) sysprofiler.Report {
	t.Helper()
	r, err := sysprofiler.Parse([]byte(profilerReport))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTheProfilerFillsInTheCaseIOBluetoothLeftOut(t *testing.T) {
	native := []Observation{{Address: "02-ab-cd-ef-00-01", Left: level(90), Right: level(80), Source: "macos-iobluetooth-private"}}
	got := fillFromSystemProfiler(native, report(t))
	o := got[0]
	if *o.Left != 90 || *o.Right != 80 {
		t.Errorf("native levels were replaced: left=%d right=%d", *o.Left, *o.Right)
	}
	if o.Case == nil || *o.Case != 37 {
		t.Fatalf("case=%v, want 37", o.Case)
	}
}

func TestTheProfilerAddsConnectedDevicesWithNoNativeReading(t *testing.T) {
	got := fillFromSystemProfiler(nil, report(t))
	if len(got) != 2 {
		t.Fatalf("got %d observations, want the AirPods and the keyboard: %+v", len(got), got)
	}
	keyboard := got[1]
	if keyboard.Percentage != 84 || keyboard.Left != nil || keyboard.Source != systemProfilerSource {
		t.Errorf("keyboard=%+v, want a single 84%% battery", keyboard)
	}
}

func TestTheProfilerNeverSplitsASingleBattery(t *testing.T) {
	native := []Observation{{Address: "02:AB:CD:EF:00:01", Percentage: 70, Source: "macos-hid"}}
	got := fillFromSystemProfiler(native, report(t))
	if got[0].Case != nil || got[0].Percentage != 70 {
		t.Errorf("a single battery reading changed: %+v", got[0])
	}
}

func TestTheCaseIsFilledInEvenWhenTheProfilerCallsTheSetDisconnected(t *testing.T) {
	r, err := sysprofiler.Parse([]byte(`{"SPBluetoothDataType":[{"device_not_connected":[
	  {"AirPods Pro":{"device_address":"02:AB:CD:EF:00:01","device_batteryLevelCase":"37%","device_batteryLevelLeft":"98%"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	native := []Observation{{Address: "02-ab-cd-ef-00-01", Left: level(98), Right: level(100)}}
	if got := fillFromSystemProfiler(native, r); got[0].Case == nil || *got[0].Case != 37 {
		t.Fatalf("case = %v, want 37", got[0].Case)
	}
	if got := fillFromSystemProfiler(nil, r); len(got) != 0 {
		t.Errorf("a set with no native reading was added while listed as disconnected: %+v", got)
	}
}
