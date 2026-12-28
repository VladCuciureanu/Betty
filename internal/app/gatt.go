package app

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// GATTValue is a characteristic or descriptor value read from a device, or
// one it notified.
type GATTValue struct {
	DeviceID       string
	Characteristic string
	// Descriptor is set for a descriptor's value.
	Descriptor string
	Value      []byte
}

// GATTWrite reports a write to a characteristic or descriptor.
type GATTWrite struct {
	DeviceID       string
	Characteristic string
	Descriptor     string
	Bytes          int
	WithResponse   bool
}

// GATTMTU is a connection's ATT MTU.
type GATTMTU struct {
	DeviceID string
	MTU      int
}

// GATTCases are the use cases on a BLE device's GATT database. They find
// the device the way every other use case does.
type GATTCases struct {
	devices *Service
	gatt    GATT
}

// withBLE runs op with the BLE address of the device query names.
func (g GATTCases) withBLE(ctx context.Context, query string, op func(d domain.Device, address string) error) error {
	return g.devices.withDevice(ctx, query, func(_ []domain.Device, d domain.Device) error {
		address, err := requireBLE(d)
		if err != nil {
			return err
		}
		return op(d, address)
	})
}

// Services lists the primary services of the device query names.
func (g GATTCases) Services(ctx context.Context, query string) ([]domain.GATTService, error) {
	var out []domain.GATTService
	err := g.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = g.gatt.Services(ctx, address)
		return err
	})
	return nonNil(out), err
}

// Characteristics lists the characteristics of the device query names,
// of one service when service is not "".
func (g GATTCases) Characteristics(ctx context.Context, query, service string) ([]domain.GATTCharacteristic, error) {
	var out []domain.GATTCharacteristic
	err := g.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = g.gatt.Characteristics(ctx, address, service)
		return err
	})
	return nonNil(out), err
}

// Descriptors lists the descriptors of a characteristic.
func (g GATTCases) Descriptors(ctx context.Context, query, characteristic string) ([]domain.GATTDescriptor, error) {
	var out []domain.GATTDescriptor
	err := g.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = g.gatt.Descriptors(ctx, address, characteristic)
		return err
	})
	return nonNil(out), err
}

// Read reads a characteristic.
func (g GATTCases) Read(ctx context.Context, query, characteristic string) (GATTValue, error) {
	var out GATTValue
	err := g.withBLE(ctx, query, func(d domain.Device, address string) error {
		data, err := g.gatt.Read(ctx, address, characteristic)
		out = GATTValue{DeviceID: d.ID, Characteristic: characteristic, Value: data}
		return err
	})
	return out, err
}

// Write writes value to a characteristic, waiting for the device's
// response when withResponse is set.
func (g GATTCases) Write(ctx context.Context, query, characteristic string, value []byte, withResponse bool) (GATTWrite, error) {
	var out GATTWrite
	err := g.withBLE(ctx, query, func(d domain.Device, address string) error {
		out = GATTWrite{DeviceID: d.ID, Characteristic: characteristic, Bytes: len(value), WithResponse: withResponse}
		return g.gatt.Write(ctx, address, characteristic, value, !withResponse)
	})
	return out, err
}

// ReadDescriptor reads a descriptor of a characteristic.
func (g GATTCases) ReadDescriptor(ctx context.Context, query, characteristic, descriptor string) (GATTValue, error) {
	var out GATTValue
	err := g.withBLE(ctx, query, func(d domain.Device, address string) error {
		data, err := g.gatt.ReadDescriptor(ctx, address, characteristic, descriptor)
		out = GATTValue{DeviceID: d.ID, Characteristic: characteristic, Descriptor: descriptor, Value: data}
		return err
	})
	return out, err
}

// WriteDescriptor writes value to a descriptor of a characteristic.
func (g GATTCases) WriteDescriptor(ctx context.Context, query, characteristic, descriptor string, value []byte) (GATTWrite, error) {
	var out GATTWrite
	err := g.withBLE(ctx, query, func(d domain.Device, address string) error {
		out = GATTWrite{DeviceID: d.ID, Characteristic: characteristic, Descriptor: descriptor, Bytes: len(value), WithResponse: true}
		return g.gatt.WriteDescriptor(ctx, address, characteristic, descriptor, value)
	})
	return out, err
}

// MTU returns the ATT MTU of the connection to the device query
// names.
func (g GATTCases) MTU(ctx context.Context, query string) (GATTMTU, error) {
	var out GATTMTU
	err := g.withBLE(ctx, query, func(d domain.Device, address string) error {
		mtu, err := g.gatt.MTU(ctx, address)
		out = GATTMTU{DeviceID: d.ID, MTU: mtu}
		return err
	})
	return out, err
}

// Watch reports each notification of a characteristic until ctx ends
// or the link drops.
func (g GATTCases) Watch(ctx context.Context, query, characteristic string, emit func(GATTValue) error) error {
	return g.withBLE(ctx, query, func(d domain.Device, address string) error {
		return g.gatt.Watch(ctx, address, characteristic, func(data []byte) error {
			return emit(GATTValue{DeviceID: d.ID, Characteristic: characteristic, Value: data})
		})
	})
}
