//go:build darwin

package l2cap

import (
	"strings"
	"testing"

	"github.com/vladcuciureanu/betty/internal/infra/ioreturn"
)

func TestNativeErrorIncludesSymbolAndHexCode(t *testing.T) {
	code := ioreturn.Error
	err := nativeError("open", int(int32(code)))
	message := err.Error()
	if !strings.Contains(message, "kIOReturnError") || !strings.Contains(message, "0xe00002bc") {
		t.Fatalf("unexpected native error: %s", message)
	}
}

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
