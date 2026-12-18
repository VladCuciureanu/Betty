package sysprofiler

import (
	"os"
	"testing"
)

func fixture(t *testing.T) Report {
	t.Helper()
	data, err := os.ReadFile("testdata/macos27.json")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestAirPodsAreReadWithTheirCaseAndModel(t *testing.T) {
	d, ok := fixture(t).Find("02-ab-cd-ef-00-01")
	if !ok {
		t.Fatal("AirPods not found by a hyphenated address")
	}
	if !d.Connected || d.Name != "Alex’s AirPods Pro" || d.MinorType != "Headphones" || d.Firmware != "9B47" {
		t.Errorf("device = %+v", d)
	}
	if d.VendorID == nil || *d.VendorID != 0x004c || d.ProductID == nil || *d.ProductID != 0x2024 {
		t.Errorf("vendor %v product %v, want 0x004C 0x2024", d.VendorID, d.ProductID)
	}
	if d.Battery.Case == nil || *d.Battery.Case != 37 || *d.Battery.Left != 99 || *d.Battery.Right != 100 || d.Battery.Main != nil {
		t.Errorf("battery = %+v", d.Battery)
	}
	if d.RSSI == nil || *d.RSSI != -47 {
		t.Errorf("rssi = %v", d.RSSI)
	}
}

func TestDisconnectedDevicesAreListedWithoutLiveValues(t *testing.T) {
	d, ok := fixture(t).Find("02:AB:CD:EF:00:02")
	if !ok {
		t.Fatal("speaker not found")
	}
	if d.Connected || d.RSSI != nil || d.Battery != (Battery{}) {
		t.Errorf("device = %+v", d)
	}
	if d.VendorID == nil || *d.VendorID != 0x0057 {
		t.Errorf("vendor = %v, want 0x0057 from \"0x0057 (JBL)\"", d.VendorID)
	}
}

func TestMalformedEntriesAreSkippedOrLeftUnset(t *testing.T) {
	report, err := Parse([]byte(`{"SPBluetoothDataType":[{"device_connected":[
	  {"No address":{"device_vendorID":"0x004C"}},
	  {"Odd":{"device_address":"AA:BB:CC:DD:EE:FF","device_vendorID":"Apple","device_productID":"0x12345","device_batteryLevelMain":"120%","device_rssi":"loud"}}
	]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Devices) != 1 {
		t.Fatalf("devices = %+v", report.Devices)
	}
	d := report.Devices[0]
	if d.VendorID != nil || d.ProductID != nil || d.Battery.Main != nil || d.RSSI != nil {
		t.Errorf("bad values were kept: %+v", d)
	}
}

func TestOutputThatIsNotJSONIsAnError(t *testing.T) {
	if _, err := Parse([]byte("not json")); err == nil {
		t.Error("no error")
	}
}
