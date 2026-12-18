package main

import (
	"context"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/ble"
)

// singleAdapter, like the macOS and Windows backends, can't select an
// adapter.
type singleAdapter struct{}

func (singleAdapter) Capabilities() domain.Capabilities               { return domain.Capabilities{} }
func (singleAdapter) Scan(context.Context) ([]domain.Device, error)   { return nil, nil }
func (singleAdapter) List(context.Context) ([]domain.Device, error)   { return nil, nil }
func (singleAdapter) Pair(context.Context, domain.Device) error       { return nil }
func (singleAdapter) Unpair(context.Context, domain.Device) error     { return nil }
func (singleAdapter) Connect(context.Context, domain.Device) error    { return nil }
func (singleAdapter) Disconnect(context.Context, domain.Device) error { return nil }

func TestSelectingAnAdapterNeedsAPlatformThatHasSeveral(t *testing.T) {
	if err := selectAdapter(singleAdapter{}, ble.New(), "hci1"); domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}
