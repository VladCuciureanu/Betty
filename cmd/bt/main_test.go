package main

import (
	"context"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/ble"
	"github.com/vladcuciureanu/betty/internal/infra/platform"
)

type adapters struct{ list []domain.Adapter }

func (a adapters) Adapters(context.Context) ([]domain.Adapter, error) { return a.list, nil }
func (adapters) SetAdapter(context.Context, domain.AdapterChange) (domain.Adapter, error) {
	return domain.Adapter{}, nil
}

func TestSelectingAnAdapterNeedsAPlatformThatHasSeveral(t *testing.T) {
	if _, err := chooseAdapter(platform.Stack{}, ble.New(), "hci1"); domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}

func TestAChosenAdapterGivesItsAddressToDriverChannels(t *testing.T) {
	var selected string
	stack := platform.Stack{
		Adapters:      adapters{list: []domain.Adapter{{ID: "hci0", Address: "AA:AA:AA:AA:AA:AA"}, {ID: "hci1", Address: "BB:BB:BB:BB:BB:BB"}}},
		SelectAdapter: func(id string) error { selected = id; return nil },
	}
	client := ble.New()
	address, err := chooseAdapter(stack, client, "hci1")
	if domain.AsError(err) != nil && domain.AsError(err).Code == domain.CodeUnsupported {
		t.Skip("the BLE client can't choose an adapter on this platform")
	}
	if err != nil || selected != "hci1" || address != "BB:BB:BB:BB:BB:BB" {
		t.Fatalf("address=%q selected=%q err=%v", address, selected, err)
	}
}
