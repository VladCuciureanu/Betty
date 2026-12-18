//go:build darwin

package rfcomm

import (
	"context"

	"github.com/vladcuciureanu/betty/internal/infra/drivers"
	"github.com/vladcuciureanu/betty/internal/infra/iobtchannel"
)

type darwinHost struct{ channels iobtchannel.Host }

// New returns this platform's RFCOMM host. local is the address of the adapter
// channels leave from, or "" to let the OS choose; platforms with one
// adapter ignore it.
func New(string) (drivers.RFCOMMHost, error) {
	return &darwinHost{channels: iobtchannel.Host{Name: "RFCOMM", Prefix: "rfcomm-darwin-"}}, nil
}

func (h *darwinHost) OpenRFCOMM(ctx context.Context, deviceID, serviceUUID string) (string, error) {
	address, err := iobtchannel.Address(deviceID)
	if err != nil {
		return "", err
	}
	id, _, err := h.channels.OpenRFCOMM(ctx, address, serviceUUID)
	return id, err
}

func (h *darwinHost) ReadRFCOMM(ctx context.Context, channelID string, max int) ([]byte, error) {
	return h.channels.Read(ctx, channelID, max)
}

func (h *darwinHost) WriteRFCOMM(ctx context.Context, channelID string, data []byte) (int, error) {
	return h.channels.Write(ctx, channelID, data)
}

func (h *darwinHost) CloseRFCOMM(ctx context.Context, channelID string) error {
	return h.channels.Close(ctx, channelID)
}
