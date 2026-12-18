//go:build !linux && !darwin && !windows

package rfcomm

import (
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
)

// New returns this platform's RFCOMM host. local is the address of the adapter
// channels leave from, or "" to let the OS choose; platforms with one
// adapter ignore it.
func New(string) (drivers.RFCOMMHost, error) { return drivers.UnsupportedRFCOMMHost{}, nil }
