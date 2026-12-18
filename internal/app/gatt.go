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

// withBLE runs op with the BLE address of the device query names.
func (s *Service) withBLE(ctx context.Context, query string, op func(d domain.Device, address string) error) error {
	return s.withDevice(ctx, query, func(_ []domain.Device, d domain.Device) error {
		address, err := requireBLE(d)
		if err != nil {
			return err
		}
		return op(d, address)
	})
}

// GATTServices lists the primary services of the device query names.
func (s *Service) GATTServices(ctx context.Context, query string) ([]domain.GATTService, error) {
	var out []domain.GATTService
	err := s.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = s.ports.GATT.Services(ctx, address)
		return err
	})
	return nonNil(out), err
}

// GATTCharacteristics lists the characteristics of the device query names,
// of one service when service is not "".
func (s *Service) GATTCharacteristics(ctx context.Context, query, service string) ([]domain.GATTCharacteristic, error) {
	var out []domain.GATTCharacteristic
	err := s.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = s.ports.GATT.Characteristics(ctx, address, service)
		return err
	})
	return nonNil(out), err
}

// GATTDescriptors lists the descriptors of a characteristic.
func (s *Service) GATTDescriptors(ctx context.Context, query, characteristic string) ([]domain.GATTDescriptor, error) {
	var out []domain.GATTDescriptor
	err := s.withBLE(ctx, query, func(_ domain.Device, address string) (err error) {
		out, err = s.ports.GATT.Descriptors(ctx, address, characteristic)
		return err
	})
	return nonNil(out), err
}

// GATTRead reads a characteristic.
func (s *Service) GATTRead(ctx context.Context, query, characteristic string) (GATTValue, error) {
	var out GATTValue
	err := s.withBLE(ctx, query, func(d domain.Device, address string) error {
		data, err := s.ports.GATT.Read(ctx, address, characteristic)
		out = GATTValue{DeviceID: d.ID, Characteristic: characteristic, Value: data}
		return err
	})
	return out, err
}

// GATTWriteValue writes value to a characteristic, waiting for the device's
// response when withResponse is set.
func (s *Service) GATTWriteValue(ctx context.Context, query, characteristic string, value []byte, withResponse bool) (GATTWrite, error) {
	var out GATTWrite
	err := s.withBLE(ctx, query, func(d domain.Device, address string) error {
		out = GATTWrite{DeviceID: d.ID, Characteristic: characteristic, Bytes: len(value), WithResponse: withResponse}
		return s.ports.GATT.Write(ctx, address, characteristic, value, !withResponse)
	})
	return out, err
}

// GATTReadDescriptor reads a descriptor of a characteristic.
func (s *Service) GATTReadDescriptor(ctx context.Context, query, characteristic, descriptor string) (GATTValue, error) {
	var out GATTValue
	err := s.withBLE(ctx, query, func(d domain.Device, address string) error {
		data, err := s.ports.GATT.ReadDescriptor(ctx, address, characteristic, descriptor)
		out = GATTValue{DeviceID: d.ID, Characteristic: characteristic, Descriptor: descriptor, Value: data}
		return err
	})
	return out, err
}

// GATTWriteDescriptor writes value to a descriptor of a characteristic.
func (s *Service) GATTWriteDescriptor(ctx context.Context, query, characteristic, descriptor string, value []byte) (GATTWrite, error) {
	var out GATTWrite
	err := s.withBLE(ctx, query, func(d domain.Device, address string) error {
		out = GATTWrite{DeviceID: d.ID, Characteristic: characteristic, Descriptor: descriptor, Bytes: len(value), WithResponse: true}
		return s.ports.GATT.WriteDescriptor(ctx, address, characteristic, descriptor, value)
	})
	return out, err
}

// GATTMTUOf returns the ATT MTU of the connection to the device query
// names.
func (s *Service) GATTMTUOf(ctx context.Context, query string) (GATTMTU, error) {
	var out GATTMTU
	err := s.withBLE(ctx, query, func(d domain.Device, address string) error {
		mtu, err := s.ports.GATT.MTU(ctx, address)
		out = GATTMTU{DeviceID: d.ID, MTU: mtu}
		return err
	})
	return out, err
}

// GATTWatch reports each notification of a characteristic until ctx ends
// or the link drops.
func (s *Service) GATTWatch(ctx context.Context, query, characteristic string, emit func(GATTValue) error) error {
	return s.withBLE(ctx, query, func(d domain.Device, address string) error {
		return s.ports.GATT.Watch(ctx, address, characteristic, func(data []byte) error {
			return emit(GATTValue{DeviceID: d.ID, Characteristic: characteristic, Value: data})
		})
	})
}
