package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Mutation reports the state after pair, unpair, connect, or disconnect.
// Changed is false when the device was already in that state.
type Mutation struct {
	DeviceID  string
	Name      string
	Action    string
	Changed   bool
	Paired    bool
	Connected bool
}

// Pair pairs with the device query names.
func (s *Service) Pair(ctx context.Context, query string) (Mutation, error) {
	return s.mutate(ctx, query, "pair")
}

// Unpair removes the pairing with the device query names.
func (s *Service) Unpair(ctx context.Context, query string) (Mutation, error) {
	return s.mutate(ctx, query, "unpair")
}

// Connect connects the paired device query names.
func (s *Service) Connect(ctx context.Context, query string) (Mutation, error) {
	return s.mutate(ctx, query, "connect")
}

// Disconnect disconnects the device query names.
func (s *Service) Disconnect(ctx context.Context, query string) (Mutation, error) {
	return s.mutate(ctx, query, "disconnect")
}

// mutate changes pairing or connection state. Asking for the state a device
// is already in succeeds without doing anything, so scripts can repeat it.
func (s *Service) mutate(ctx context.Context, query, action string) (Mutation, error) {
	var result Mutation
	err := s.withDevice(ctx, query, func(_ []domain.Device, d domain.Device) error {
		result = Mutation{DeviceID: d.ID, Name: d.Name, Action: action, Paired: d.Paired, Connected: d.Connected}
		radio := s.ports.Radio
		switch action {
		case "pair":
			if result.Changed = !d.Paired; result.Changed {
				result.Paired = true
				return radio.Pair(ctx, d)
			}
		case "unpair":
			if result.Changed = d.Paired; result.Changed {
				result.Paired, result.Connected = false, false
				return radio.Unpair(ctx, d)
			}
		case "connect":
			if result.Changed = !d.Connected; result.Changed {
				result.Connected = true
				return radio.Connect(ctx, d)
			}
		case "disconnect":
			if result.Changed = d.Connected; result.Changed {
				result.Connected = false
				return radio.Disconnect(ctx, d)
			}
		}
		return nil
	})
	return result, err
}
