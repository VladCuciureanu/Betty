//go:build !darwin && !linux && !windows

package l2cap

import "github.com/vladcuciureanu/betty/internal/infra/drivers"

func New() driver.Host { return driver.UnsupportedHost{} }
