package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// DriverAdmin installs, removes and checks drivers.
type DriverAdmin struct{ registry DriverRegistry }

func (a DriverAdmin) drivers() (DriverRegistry, error) {
	if a.registry == nil {
		return nil, domain.NewError(domain.CodeUnsupported, "optional drivers are unavailable")
	}
	return a.registry, nil
}

// List lists the installed drivers.
func (a DriverAdmin) List() ([]domain.Driver, error) {
	drivers, err := a.drivers()
	if err != nil {
		return nil, err
	}
	items, err := drivers.List()
	return nonNil(items), err
}

// Install installs the driver executable at source.
func (a DriverAdmin) Install(ctx context.Context, source string) (domain.Driver, error) {
	drivers, err := a.drivers()
	if err != nil {
		return domain.Driver{}, err
	}
	return drivers.Install(ctx, source)
}

// Upgrade replaces an installed driver with the executable at source.
func (a DriverAdmin) Upgrade(ctx context.Context, source string) (domain.Driver, error) {
	drivers, err := a.drivers()
	if err != nil {
		return domain.Driver{}, err
	}
	return drivers.Upgrade(ctx, source)
}

// Remove removes the installed driver id.
func (a DriverAdmin) Remove(id string) error {
	drivers, err := a.drivers()
	if err != nil {
		return err
	}
	return drivers.Remove(id)
}

// ExportState copies the state of driver id to file.
func (a DriverAdmin) ExportState(id, file string) error {
	drivers, err := a.drivers()
	if err != nil {
		return err
	}
	return drivers.ExportState(id, file)
}

// ImportState replaces the state of driver id with file.
func (a DriverAdmin) ImportState(id, file string) error {
	drivers, err := a.drivers()
	if err != nil {
		return err
	}
	return drivers.ImportState(id, file)
}

// Check runs the conformance checks against a driver executable. It
// returns the results together with an error when any check failed.
func (a DriverAdmin) Check(ctx context.Context, executable string) ([]domain.DriverCheck, error) {
	drivers, err := a.drivers()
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
