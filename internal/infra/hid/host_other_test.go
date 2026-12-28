//go:build !windows

package hid

import (
	"testing"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
)

// Drivers learn from host.unavailable that HID calls fail here, so they
// don't offer what needs them.
func TestHIDIsReportedUnavailableOffWindows(t *testing.T) {
	var host drivers.Availability = New()
	got := host.Unavailable()
	if len(got) != 1 || got[0].Channel != protocol.PermissionHID || got[0].Reason == "" {
		t.Fatalf("unavailable=%+v", got)
	}
}
