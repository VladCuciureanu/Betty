package drivers

import (
	"context"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// Port adapts a Manager to the application's Drivers and DriverRegistry
// ports.
type Port struct{ Manager *Manager }

func (p Port) Inspect(ctx context.Context, devices []domain.Device, purpose app.InspectPurpose) []domain.Device {
	return p.Manager.InspectFor(ctx, devices, string(purpose))
}

func (p Port) GetProperty(ctx context.Context, devices []domain.Device, deviceID, property string) ([]domain.Device, bool, error) {
	return p.Manager.Property(ctx, devices, protocol.MethodGet, deviceID, property, nil)
}

func (p Port) SetProperty(ctx context.Context, devices []domain.Device, deviceID, property string, value domain.Value) ([]domain.Device, bool, error) {
	raw, err := encodeValue(value)
	if err != nil {
		return devices, false, domain.NewError(domain.CodeUsage, "%s cannot be sent to a driver: %v", property, err)
	}
	return p.Manager.Property(ctx, devices, protocol.MethodSet, deviceID, property, raw)
}

func (p Port) Watch(ctx context.Context, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (bool, error) {
	return p.Manager.Watch(ctx, devices, deviceID, property, onChange)
}

func (p Port) List() ([]domain.Driver, error) {
	manifests, err := p.Manager.List()
	if manifests == nil {
		return nil, err
	}
	out := make([]domain.Driver, len(manifests))
	for i, manifest := range manifests {
		out[i] = domainDriver(manifest)
	}
	return out, err
}

func (p Port) Install(ctx context.Context, source string) (domain.Driver, error) {
	manifest, err := p.Manager.Install(ctx, source)
	return domainDriver(manifest), err
}

func (p Port) Upgrade(ctx context.Context, source string) (domain.Driver, error) {
	manifest, err := p.Manager.Upgrade(ctx, source)
	return domainDriver(manifest), err
}

func (p Port) Remove(id string) error            { return p.Manager.Remove(id) }
func (p Port) ExportState(id, file string) error { return p.Manager.ExportState(id, file) }
func (p Port) ImportState(id, file string) error { return p.Manager.ImportState(id, file) }

func (Port) Check(ctx context.Context, executable string) ([]domain.DriverCheck, error) {
	results, err := Check(ctx, executable)
	if results == nil {
		return nil, err
	}
	out := make([]domain.DriverCheck, len(results))
	for i, result := range results {
		out[i] = domain.DriverCheck{Name: result.Name, Passed: result.Passed, Detail: result.Detail}
	}
	return out, err
}

func domainDriver(m protocol.Manifest) domain.Driver {
	out := domain.Driver{Protocol: m.Protocol, ID: m.ID, Name: m.Name, Version: m.Version, Permissions: m.Permissions}
	if m.Match != nil {
		out.Match = &domain.DriverMatch{CompanyIDs: m.Match.CompanyIDs, ServiceUUIDs: m.Match.ServiceUUIDs, NameContains: m.Match.NameContains}
	}
	return out
}

var (
	_ app.Drivers        = Port{}
	_ app.DriverRegistry = Port{}
)
