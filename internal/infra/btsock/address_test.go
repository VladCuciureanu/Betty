package btsock

import "testing"

func TestParseAddress(t *testing.T) {
	want := [6]byte{0x02, 0xab, 0xcd, 0xef, 0x01, 0x05}
	for _, id := range []string{"bluez:02-AB-CD-EF-01-05", "bluez:02:ab:cd:ef:01:05", "bluez:02ABCDEF0105"} {
		got, err := ParseAddress(id, "bluez:")
		if err != nil || got != want {
			t.Errorf("%s: address=%x err=%v", id, got, err)
		}
	}
	for _, id := range []string{"bluez:not-an-address", "bluez:02:AB:CD:EF:01", "bluez:02:AB:CD:EF:01:6Z"} {
		if _, err := ParseAddress(id, "bluez:"); err == nil {
			t.Errorf("%s: expected an address error", id)
		}
	}
	if got := Uint64(want); got != 0x02abcdef0105 {
		t.Errorf("Uint64=%x", got)
	}
}
