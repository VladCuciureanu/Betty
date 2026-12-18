//go:build !darwin

package sysprofiler

import (
	"context"
	"errors"
)

// Read reports that system_profiler exists only on macOS.
func Read(context.Context) (Report, error) {
	return Report{}, errors.ErrUnsupported
}
