//go:build linux

package l2cap

import "testing"

func TestLinuxAddress(t *testing.T) {
	address, err := linuxAddress("bluez:02-AB-CD-EF-01-05")
	if err != nil {
		t.Fatal(err)
	}
	want := [6]byte{0x02, 0xab, 0xcd, 0xef, 0x01, 0x05}
	if address != want {
		t.Fatalf("address=%x want=%x", address, want)
	}
}

func TestLinuxAddressRejectsOpaqueID(t *testing.T) {
	if _, err := linuxAddress("bluez:not-an-address"); err == nil {
		t.Fatal("expected address error")
	}
}
