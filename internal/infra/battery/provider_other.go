//go:build !darwin && !windows

package battery

import (
	"context"
	"io"
)

type platformProvider struct{}

func newPlatformProvider(bool) Provider { return platformProvider{} }
func (platformProvider) Batteries(context.Context) ([]Observation, error) {
	return nil, nil
}

// runHelper does nothing: only Windows reads batteries in a helper.
func runHelper(io.Writer) {}
