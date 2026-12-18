// Package app holds Betty's use cases: the queries and commands that the
// command line and bt serve offer. It reaches the operating system, BLE and
// drivers only through the ports below, which infrastructure implements.
package app

import (
	"context"
	"encoding/json"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Radio is the platform's own Bluetooth stack.
type Radio interface {
	Capabilities() domain.Capabilities
	// Scan discovers nearby devices until ctx ends.
	Scan(context.Context) ([]domain.Device, error)
	// List returns the devices the OS already knows, without scanning.
	List(context.Context) ([]domain.Device, error)
	Pair(context.Context, domain.Device) error
	Unpair(context.Context, domain.Device) error
	Connect(context.Context, domain.Device) error
	Disconnect(context.Context, domain.Device) error
}

// AdapterControl reports and changes the local Bluetooth adapters.
type AdapterControl interface {
	Adapters(context.Context) ([]domain.Adapter, error)
	// SetAdapter applies change to the default adapter and returns its
	// state read back afterwards.
	SetAdapter(context.Context, domain.AdapterChange) (domain.Adapter, error)
}

// GATT is a BLE client. Addresses are BLE endpoint addresses; a
// characteristic is a UUID or "service/characteristic".
type GATT interface {
	Scan(context.Context) ([]domain.Device, error)
	Services(ctx context.Context, address string) ([]domain.GATTService, error)
	Characteristics(ctx context.Context, address, service string) ([]domain.GATTCharacteristic, error)
	Read(ctx context.Context, address, characteristic string) ([]byte, error)
	Write(ctx context.Context, address, characteristic string, value []byte, withoutResponse bool) error
	// Watch calls onValue with each notification until ctx ends or the
	// link drops.
	Watch(ctx context.Context, address, characteristic string, onValue func([]byte) error) error
	MTU(ctx context.Context, address string) (int, error)
	Descriptors(ctx context.Context, address, characteristic string) ([]domain.GATTDescriptor, error)
	ReadDescriptor(ctx context.Context, address, characteristic, descriptor string) ([]byte, error)
	WriteDescriptor(ctx context.Context, address, characteristic, descriptor string, value []byte) error
	// DeviceInformation reads the standard Device Information Service.
	DeviceInformation(ctx context.Context, address string) (map[string]string, error)
}

// BatterySource reads the batteries the OS reports by Bluetooth address,
// such as those of HID devices.
type BatterySource interface {
	Batteries(context.Context) ([]domain.BatteryReading, error)
}

// Drivers runs Betty's optional device drivers and manages their
// installation.
type Drivers interface {
	// Inspect returns devices with what drivers add to them. Purpose is
	// "list" or "scan".
	Inspect(ctx context.Context, devices []domain.Device, purpose string) []domain.Device
	// Property asks the drivers to get or set property on the device with
	// deviceID, and returns devices as the drivers updated them. handled
	// is false when no driver took the request. When every driver asked
	// declined, the error is a DriversDeclined.
	Property(ctx context.Context, devices []domain.Device, method, deviceID, property string, value json.RawMessage) (updated []domain.Device, handled bool, err error)
	// Watch offers a watch of property to the drivers, calling onChange
	// with the devices whenever a driver reports a change. handled is false
	// when no driver takes it.
	Watch(ctx context.Context, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (handled bool, err error)

	List() ([]domain.Driver, error)
	Install(ctx context.Context, source string) (domain.Driver, error)
	Upgrade(ctx context.Context, source string) (domain.Driver, error)
	Remove(id string) error
	ExportState(id, file string) error
	ImportState(id, file string) error
	// Check runs the conformance checks against a driver executable.
	Check(ctx context.Context, executable string) ([]domain.DriverCheck, error)
}

// DriversDeclined is Drivers.Property's error when every driver asked
// answered that it doesn't handle the property and none failed. Err keeps
// the first driver's reason.
type DriversDeclined struct{ Err error }

func (d DriversDeclined) Error() string { return d.Err.Error() }
func (d DriversDeclined) Unwrap() error { return d.Err }

// Ports are what the application needs from infrastructure. Radio and GATT
// are required; the rest may be nil when the platform lacks them.
type Ports struct {
	Radio     Radio
	Adapters  AdapterControl
	GATT      GATT
	Batteries BatterySource
	Drivers   Drivers
}

// Service runs Betty's use cases. One Service may serve concurrent
// requests, as bt serve does.
type Service struct {
	ports Ports
	// scans lets one scan run at a time, across concurrent requests.
	scans chan struct{}
}

func New(ports Ports) *Service {
	return &Service{ports: ports, scans: make(chan struct{}, 1)}
}

// Capabilities reports which operations the platform supports.
func (s *Service) Capabilities() domain.Capabilities { return s.ports.Radio.Capabilities() }
