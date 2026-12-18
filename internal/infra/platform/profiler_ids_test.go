package platform

import (
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/sysprofiler"
)

func TestDevicesGetTheIDsReportedForTheirAddress(t *testing.T) {
	vendor, product := uint16(0x004c), uint16(0x2024)
	report := sysprofiler.Report{Devices: []sysprofiler.Device{{Address: "02:AB:CD:EF:00:01", VendorID: &vendor, ProductID: &product}}}
	devices := []domain.Device{
		{ID: "macos:02-ab-cd-ef-00-01", Endpoints: []domain.Endpoint{{Transport: domain.TransportClassic, Address: "02-ab-cd-ef-00-01"}}},
		{ID: "macos:02-ab-cd-ef-00-02", Endpoints: []domain.Endpoint{{Transport: domain.TransportClassic, Address: "02-ab-cd-ef-00-02"}}},
	}
	addProfilerIDs(devices, report)
	if devices[0].VendorID == nil || *devices[0].VendorID != vendor || *devices[0].ProductID != product {
		t.Errorf("AirPods got %v/%v", devices[0].VendorID, devices[0].ProductID)
	}
	if devices[1].VendorID != nil || devices[1].ProductID != nil {
		t.Error("a device missing from the report got IDs")
	}
}
