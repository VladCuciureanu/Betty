//go:build darwin

package battery

import (
	"context"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestDarwinProviderReturnsValidObservations(t *testing.T) {
	observations, err := New(false).Batteries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, observation := range observations {
		if domain.NormalizeAddress(observation.Address) == "" {
			t.Errorf("invalid address in observation: %#v", observation)
		}
		if !observation.Reading().Battery.Valid() {
			t.Errorf("invalid level in observation: %#v", observation)
		}
	}
	t.Logf("macOS HID battery observations: %#v", observations)
}
