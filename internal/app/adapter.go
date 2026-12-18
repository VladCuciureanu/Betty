package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// AdapterAdmin reports and changes the local Bluetooth adapters.
type AdapterAdmin struct{ control AdapterControl }

func (a AdapterAdmin) adapters() (AdapterControl, error) {
	if a.control == nil {
		return nil, domain.NewError(domain.CodeUnsupported, "this platform backend cannot report the Bluetooth adapter")
	}
	return a.control, nil
}

// List lists the local Bluetooth adapters.
func (a AdapterAdmin) List(ctx context.Context) ([]domain.Adapter, error) {
	adapters, err := a.adapters()
	if err != nil {
		return nil, err
	}
	list, err := adapters.Adapters(ctx)
	return nonNil(list), err
}

// Set changes the default adapter and returns its state read back
// afterwards. It fails unless the adapter really made the change.
func (a AdapterAdmin) Set(ctx context.Context, change domain.AdapterChange) (domain.Adapter, error) {
	adapters, err := a.adapters()
	if err != nil {
		return domain.Adapter{}, err
	}
	state, err := adapters.SetAdapter(ctx, change)
	if err != nil {
		return domain.Adapter{}, err
	}
	onOff := map[bool]string{true: "on", false: "off"}
	for _, setting := range []struct {
		name       string
		want, have *bool
	}{{"power", change.Powered, state.Powered}, {"discoverable", change.Discoverable, state.Discoverable}} {
		if setting.want != nil && setting.have != nil && *setting.want != *setting.have {
			return domain.Adapter{}, domain.NewError(domain.CodeUnavailable, "the adapter did not change %s to %s", setting.name, onOff[*setting.want])
		}
	}
	if change.Name != nil && state.Name != "" && state.Name != *change.Name {
		return domain.Adapter{}, domain.NewError(domain.CodeUnavailable, "the adapter is named %q, not %q", state.Name, *change.Name)
	}
	return state, nil
}
