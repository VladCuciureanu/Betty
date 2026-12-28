package domain

import "testing"

func TestParseAddressAcceptsEverySpelling(t *testing.T) {
	want := Address{0x02, 0xab, 0xcd, 0xef, 0x00, 0x01}
	for _, value := range []string{
		"02:AB:CD:EF:00:01",
		"02:ab:cd:ef:00:01",
		"02-AB-CD-EF-00-01",
		"02ABCDEF0001",
		" 02:AB:CD:EF:00:01\n",
	} {
		got, ok := ParseAddress(value)
		if !ok || got != want {
			t.Errorf("ParseAddress(%q) = %v, %v", value, got, ok)
		}
	}
}

func TestParseAddressRejectsWhatIsNotAnAddress(t *testing.T) {
	for _, value := range []string{
		"",
		"not-an-address",
		"02:AB:CD:EF:00",
		"02:AB:CD:EF:00:0Z",
		"02:AB:CD:EF:00:01:00",
		"02:AB-CD:EF:00:01",
		"02.AB.CD.EF.00.01",
		"02ABCDEF00010",
		"02::::CD:EF:00:01",
		"0x02ABCDEF00",
	} {
		if got, ok := ParseAddress(value); ok {
			t.Errorf("ParseAddress(%q) = %v, want no address", value, got)
		}
	}
}

func TestAddressStringIsUpperCaseWithColons(t *testing.T) {
	if got := (Address{0x0a, 0xbb, 0, 1, 0xfe, 0x10}).String(); got != "0A:BB:00:01:FE:10" {
		t.Errorf("String() = %q", got)
	}
}
