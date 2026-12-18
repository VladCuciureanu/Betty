package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func (s *Service) drivers() (DriverRegistry, error) {
	if s.ports.Registry == nil {
		return nil, domain.NewError(domain.CodeUnsupported, "optional drivers are unavailable")
	}
	return s.ports.Registry, nil
}

// ListDrivers lists the installed drivers.
func (s *Service) ListDrivers() ([]domain.Driver, error) {
	drivers, err := s.drivers()
	if err != nil {
		return nil, err
	}
	items, err := drivers.List()
	return nonNil(items), err
}

// InstallDriver installs the driver executable at source.
func (s *Service) InstallDriver(ctx context.Context, source string) (domain.Driver, error) {
	drivers, err := s.drivers()
	if err != nil {
		return domain.Driver{}, err
	}
	return drivers.Install(ctx, source)
}

// UpgradeDriver replaces an installed driver with the executable at source.
func (s *Service) UpgradeDriver(ctx context.Context, source string) (domain.Driver, error) {
	drivers, err := s.drivers()
	if err != nil {
		return domain.Driver{}, err
	}
	return drivers.Upgrade(ctx, source)
}

// RemoveDriver removes the installed driver id.
func (s *Service) RemoveDriver(id string) error {
	drivers, err := s.drivers()
	if err != nil {
		return err
	}
	return drivers.Remove(id)
}

// ExportDriverState copies the state of driver id to file.
func (s *Service) ExportDriverState(id, file string) error {
	drivers, err := s.drivers()
	if err != nil {
		return err
	}
	return drivers.ExportState(id, file)
}

// ImportDriverState replaces the state of driver id with file.
func (s *Service) ImportDriverState(id, file string) error {
	drivers, err := s.drivers()
	if err != nil {
		return err
	}
	return drivers.ImportState(id, file)
}

// CheckDriver runs the conformance checks against a driver executable. It
// returns the results together with an error when any check failed.
func (s *Service) CheckDriver(ctx context.Context, executable string) ([]domain.DriverCheck, error) {
	drivers, err := s.drivers()
	if err != nil {
		return nil, err
	}
	results, err := drivers.Check(ctx, executable)
	if err != nil {
		return nil, err
	}
	failed := 0
	for _, result := range results {
		if !result.Passed {
			failed++
		}
	}
	if failed > 0 {
		return results, domain.NewError(domain.CodeUnsupported, "the driver failed %d of %d conformance checks", failed, len(results))
	}
	return results, nil
}
