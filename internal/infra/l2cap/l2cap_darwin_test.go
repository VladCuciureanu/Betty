//go:build darwin

package l2cap

import "testing"

func TestTheAAPChannelIsUnavailableOnceMacOSRefusesIt(t *testing.T) {
	if macOSMajor() == 0 {
		t.Fatal("the macOS version is unreadable")
	}
	h := &darwinHost{}
	if macOSMajor() < 27 && len(h.Unavailable()) != 0 {
		t.Fatalf("unavailable before any refusal: %+v", h.Unavailable())
	}
	h.aapRefused.Store(true)
	got := h.Unavailable()
	if len(got) != 1 || got[0].PSM != aapPSM || got[0].Reason != aapRefusal {
		t.Fatalf("unavailable=%+v", got)
	}
}
