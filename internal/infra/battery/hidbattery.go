// Package hidbattery collects battery observations from the operating system,
// mostly its HID stack, and correlates them with Betty devices by stable
// transport identity.
package battery

import (
	"context"
	"io"

	"github.com/vladcuciureanu/betty/internal/domain"
)

type Observation struct {
	Address string `json:"address"`
	// Percentage is a single battery's level, used when no part is set.
	Percentage int `json:"percentage"`
	// Left, Right and Case are the levels of independently reported parts,
	// such as earbuds and their case. Unknown parts are nil.
	Left   *int   `json:"left,omitempty"`
	Right  *int   `json:"right,omitempty"`
	Case   *int   `json:"case,omitempty"`
	Source string `json:"source"`
}

// Reading is the observation as a domain battery reading.
func (o Observation) Reading() domain.BatteryReading {
	if o.Left == nil && o.Right == nil && o.Case == nil {
		return domain.BatteryReading{Address: o.Address, Battery: domain.SingleBattery(o.Percentage)}
	}
	var battery domain.Battery
	for _, part := range []struct {
		level *int
		into  **domain.BatteryPart
	}{{o.Left, &battery.Left}, {o.Right, &battery.Right}, {o.Case, &battery.Case}} {
		if part.level != nil {
			*part.into = &domain.BatteryPart{Level: *part.level}
		}
	}
	return domain.BatteryReading{Address: o.Address, Battery: battery}
}

// Readings converts observations to domain battery readings.
func Readings(observations []Observation) []domain.BatteryReading {
	out := make([]domain.BatteryReading, len(observations))
	for i, o := range observations {
		out[i] = o.Reading()
	}
	return out
}

type Provider interface {
	Batteries(context.Context) ([]Observation, error)
}

// New returns this platform's battery provider. servesHelper says that this
// executable runs ServeHelper first, as bt does, so the provider may start
// it as the Windows battery helper; nothing else, such as a test binary,
// should say so.
func New(servesHelper bool) Provider { return newPlatformProvider(servesHelper) }

// Source adapts a Provider to the application's battery source.
type Source struct{ Provider Provider }

func (s Source) Batteries(ctx context.Context) ([]domain.BatteryReading, error) {
	observations, err := s.Provider.Batteries(ctx)
	return Readings(observations), err
}

// helperArgument, as the only argument, makes bt run as the battery helper
// that Windows needs (see provider_windows.go).
const helperArgument = "__hid-battery-helper"

// ServeHelper must be called first in bt's main. When args ask for the
// battery helper it runs it, writing to stdout, and returns true, and bt
// should exit.
func ServeHelper(args []string, stdout io.Writer) bool {
	if len(args) == 1 && args[0] == helperArgument {
		runHelper(stdout)
		return true
	}
	return false
}
