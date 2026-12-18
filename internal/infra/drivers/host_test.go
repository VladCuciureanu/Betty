package drivers

import (
	"testing"

	protocol "github.com/vladcuciureanu/betty/driver"
)

func TestRequestsListEveryChannelTheHostsCannotOpen(t *testing.T) {
	m := New()
	m.UseHosts(Hosts{L2CAP: UnsupportedHost{}, HID: UnsupportedHIDHost{}})
	got := map[string]bool{}
	for _, u := range m.hostInfo().Unavailable {
		got[u.Channel] = u.Reason != ""
	}
	for _, channel := range []string{protocol.PermissionL2CAP, protocol.PermissionHID} {
		if !got[channel] {
			t.Errorf("%s is missing or has no reason: %v", channel, got)
		}
	}
}
