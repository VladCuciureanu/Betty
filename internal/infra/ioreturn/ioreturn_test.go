package ioreturn

import (
	"strings"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestFailuresNameTheCodeAndClassifyIt(t *testing.T) {
	err := Failure("L2CAP", "open", Offline)
	e := domain.AsError(err)
	if e.Code != domain.CodeDisconnected || !strings.Contains(e.Message, "kIOReturnOffline") || !strings.Contains(e.Message, "0xe00002d7") {
		t.Fatalf("err=%v code=%s", err, e.Code)
	}
	if Code(0xdeadbeef) != domain.CodeUnavailable || Name(0xdeadbeef) != "unknown IOReturn" {
		t.Fatal("an unknown code must be unavailable and say so")
	}
}
