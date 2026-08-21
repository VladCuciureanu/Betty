//go:build windows

package l2cap

import "testing"

func TestWindowsAddress(t *testing.T) {
	address, err := windowsAddress("windows:02:AB:CD:EF:01:05")
	if err != nil {
		t.Fatal(err)
	}
	if address != 0x02abcdef0105 {
		t.Fatalf("address=%012x", address)
	}
}

func TestWindowsAddressRejectsOpaqueID(t *testing.T) {
	if _, err := windowsAddress("windows:not-an-address"); err == nil {
		t.Fatal("expected address error")
	}
}
