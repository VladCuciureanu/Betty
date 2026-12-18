package btsock

import (
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestAnAdapterIsBoundOnlyOnceChosen(t *testing.T) {
	var a Adapter
	// No adapter chosen: nothing is bound, so even an invalid socket passes.
	if err := a.BindL2CAP(-1); err != nil {
		t.Fatalf("unchosen adapter bound: %v", err)
	}
	if err := a.UseAdapter("not an address"); domain.AsError(err).Code != domain.CodeUsage {
		t.Fatalf("err=%v", err)
	}
	if err := a.UseAdapter("AA:BB:CC:DD:EE:FF"); err != nil || a.address != [6]byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff} {
		t.Fatalf("address=%x err=%v", a.address, err)
	}
	if err := a.BindL2CAP(-1); err == nil {
		t.Fatal("binding an invalid socket succeeded")
	}
}
