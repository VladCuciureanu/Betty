//go:build linux

package l2cap

import (
	"context"
	"errors"
	"fmt"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/btsock"
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
	"golang.org/x/sys/unix"
)

type linuxHost struct {
	btsock.Adapter
	channels *btsock.Channels
}

// New returns this platform's L2CAP host. local is the address of the adapter
// channels leave from, or "" to let the OS choose; platforms with one
// adapter ignore it.
func New(local string) (drivers.Host, error) {
	h := &linuxHost{channels: btsock.NewChannels("L2CAP", "linux-")}
	return h, h.Use(local)
}

func (h *linuxHost) OpenL2CAP(ctx context.Context, deviceID string, psm uint16) (string, error) {
	address, err := btsock.ParseAddress(deviceID, "bluez:")
	if err != nil {
		return "", err
	}
	fd, err := unix.Socket(unix.AF_BLUETOOTH, unix.SOCK_SEQPACKET|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.BTPROTO_L2CAP)
	if err != nil {
		return "", btsock.Error("open L2CAP socket", err)
	}
	if err := h.BindL2CAP(fd); err != nil {
		_ = unix.Close(fd)
		return "", err
	}
	// unix.SockaddrL2 takes the address in display order.
	if err := btsock.Connect(ctx, fd, &unix.SockaddrL2{PSM: psm, Addr: address}); err != nil {
		_ = unix.Close(fd)
		if ctx.Err() != nil {
			return "", err
		}
		return "", btsock.Error(fmt.Sprintf("connect L2CAP PSM 0x%04x", psm), err)
	}
	return h.channels.Add(fd), nil
}

func (h *linuxHost) ReadL2CAP(ctx context.Context, channelID string, max int) ([]byte, error) {
	var data []byte
	err := h.channels.Use(channelID, func(fd int) error {
		var err error
		data, err = btsock.Read(ctx, fd, max)
		// SOCK_SEQPACKET never delivers empty packets, so zero bytes means
		// the peer closed the channel.
		if errors.Is(err, btsock.ErrPeerClosed) {
			return domain.NewError(domain.CodeDisconnected, "L2CAP channel closed by the device")
		}
		return btsock.Error("read L2CAP channel", err)
	})
	return data, err
}

func (h *linuxHost) WriteL2CAP(ctx context.Context, channelID string, data []byte) (int, error) {
	var written int
	err := h.channels.Use(channelID, func(fd int) error {
		var err error
		written, err = btsock.Write(ctx, fd, data)
		return btsock.Error("write L2CAP channel", err)
	})
	return written, err
}

func (h *linuxHost) CloseL2CAP(_ context.Context, channelID string) error {
	return h.channels.Close(channelID)
}
