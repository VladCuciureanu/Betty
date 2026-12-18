//go:build !darwin && !linux && !windows

package l2cap

import "github.com/vladcuciureanu/betty/internal/infra/drivers"

// New returns this platform's L2CAP host. local is the address of the adapter
// channels leave from, or "" to let the OS choose; platforms with one
// adapter ignore it.
func New(string) (drivers.Host, error) { return drivers.UnsupportedHost{}, nil }
