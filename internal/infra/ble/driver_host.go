package ble

import (
	"context"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
)

// DriverHost serves drivers' GATT host calls over the client.
func (b *TinyGo) DriverHost() drivers.GATTHost { return gattHost{b} }

type gattHost struct{ ble *TinyGo }

func (h gattHost) OpenGATT(ctx context.Context, address string) (drivers.GATTConnection, error) {
	conn, err := h.ble.Open(ctx, address)
	if err != nil {
		return nil, err
	}
	return gattConnection{conn}, nil
}

type gattConnection struct{ *Conn }

func (c gattConnection) Services(ctx context.Context) ([]protocol.GATTService, error) {
	services, err := c.Conn.Services(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.GATTService, len(services))
	for i, service := range services {
		out[i] = protocol.GATTService{UUID: service.UUID, Characteristics: service.Characteristics}
	}
	return out, nil
}
