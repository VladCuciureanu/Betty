// Package app holds Betty's use cases: the queries and commands that the
// command line and bt serve offer. It reaches the operating system, BLE and
// drivers only through the ports below, which infrastructure implements.
package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Radio is the platform's own Bluetooth stack. The use cases rely on how
// stacks behave, not on which one it is:
//   - List may stop returning a device that is still in range, as BlueZ
//     forgets an unpaired device once it disconnects. A device missing from
//     List is looked for with a scan, and its properties are read again.
//   - A scan may need several seconds to find a Classic device, as BlueZ
//     alternates about 5 seconds of LE scanning with Classic inquiry.
//   - A scan may overrun ctx, as a Windows inquiry does; the next scan
//     waits for it to really end.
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
	// ReadService reads every readable characteristic of service in one
	// connection, keyed by 16-bit UUID for standard characteristics and by
	// lowercase full UUID for others.
	ReadService(ctx context.Context, address, service string) (map[string][]byte, error)
}

// BatterySource reads the batteries the OS reports by Bluetooth address,
// such as those of HID devices.
type BatterySource interface {
	Batteries(context.Context) ([]domain.BatteryReading, error)
}

// InspectPurpose says which devices an inspection covers.
type InspectPurpose string

const (
	// InspectList covers only the devices the OS already knows.
	InspectList InspectPurpose = "list"
	// InspectScan also covers devices an active scan found.
	InspectScan InspectPurpose = "scan"
)

// Drivers runs Betty's optional device drivers. Each call gets the devices
// known so far, so a driver can find the one it is asked about and its
// possible matches, and returns them as the drivers updated them, with
// domain.ApplyEnrichments.
type Drivers interface {
	// Inspect returns devices with what drivers add to them. A driver
	// that fails is reported to the context's Reporter and skipped.
	Inspect(ctx context.Context, devices []domain.Device, purpose InspectPurpose) []domain.Device
	// GetProperty asks the drivers to read property on the device with
	// deviceID. handled is false when no driver took the request. When
	// every driver asked declined, the error is a DriversDeclined.
	GetProperty(ctx context.Context, devices []domain.Device, deviceID, property string) (updated []domain.Device, handled bool, err error)
	// SetProperty asks the drivers to write value to property, as
	// GetProperty reads it. The updated device holds the value afterwards.
	SetProperty(ctx context.Context, devices []domain.Device, deviceID, property string, value domain.Value) (updated []domain.Device, handled bool, err error)
	// Watch offers a watch of property to the drivers, calling onChange
	// with the devices whenever a driver reports a change. handled is false
	// when no driver takes it.
	Watch(ctx context.Context, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (handled bool, err error)
}

// DriverRegistry installs and manages drivers.
type DriverRegistry interface {
	List() ([]domain.Driver, error)
	Install(ctx context.Context, source string) (domain.Driver, error)
	Upgrade(ctx context.Context, source string) (domain.Driver, error)
	Remove(id string) error
	ExportState(id, file string) error
	ImportState(id, file string) error
	// Check runs the conformance checks against a driver executable.
	Check(ctx context.Context, executable string) ([]domain.DriverCheck, error)
}

// DriversDeclined is the Drivers property calls' error when every driver asked
// answered that it doesn't handle the property and none failed. Err keeps
// the first driver's reason.
type DriversDeclined struct {
	Err error
	// Refused says that a driver answered with an error rather than with
	// nothing: it may handle the property, but not on the device as known.
	Refused bool
}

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
	Registry  DriverRegistry
}

// Service runs Betty's use cases. Its own methods are the device use cases
// (list, scan, pair, connect, properties, watch), around the one way
// Betty finds a device; GATT, Drivers and Adapters hold the rest. One
// Service may serve concurrent requests, as bt serve does.
type Service struct {
	GATT     GATTCases
	Drivers  DriverAdmin
	Adapters AdapterAdmin

	ports Ports
	// scans lets one scan run at a time, across concurrent requests.
	scans chan struct{}
}

func New(ports Ports) *Service {
	s := &Service{ports: ports, scans: make(chan struct{}, 1)}
	s.GATT = GATTCases{devices: s, gatt: ports.GATT}
	s.Drivers = DriverAdmin{registry: ports.Registry}
	s.Adapters = AdapterAdmin{control: ports.Adapters}
	return s
}

// Capabilities reports which operations the platform supports.
func (s *Service) Capabilities() domain.Capabilities { return s.ports.Radio.Capabilities() }
