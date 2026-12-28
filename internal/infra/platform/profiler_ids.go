package platform

import (
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/sysprofiler"
)

// addProfilerIDs gives each device the vendor and product ID that
// system_profiler reports for its Classic address. IOBluetooth has no public
// way to read them.
func addProfilerIDs(devices []domain.Device, report sysprofiler.Report) {
	for i := range devices {
		d := &devices[i]
		for _, endpoint := range d.Endpoints {
			if endpoint.Transport != domain.TransportClassic {
				continue
			}
			if found, ok := report.Find(endpoint.Address); ok && (found.VendorID != nil || found.ProductID != nil) {
				d.VendorID, d.ProductID = found.VendorID, found.ProductID
				break
			}
		}
	}
}
