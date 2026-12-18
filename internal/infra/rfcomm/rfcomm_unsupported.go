//go:build !linux && !darwin && !windows

package rfcomm

import (
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
)

func New() drivers.RFCOMMHost { return drivers.UnsupportedRFCOMMHost{} }
