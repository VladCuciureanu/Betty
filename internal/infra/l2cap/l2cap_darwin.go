//go:build darwin

package l2cap

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/sys/unix"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/drivers"
	"github.com/vladcuciureanu/betty/internal/infra/iobtchannel"
	"github.com/vladcuciureanu/betty/internal/infra/ioreturn"
)

type darwinHost struct {
	channels iobtchannel.Host
	// aapRefused records that macOS refused the AAP channel, so later
	// requests tell drivers not to try it.
	aapRefused atomic.Bool
}

// New returns this platform's L2CAP host. local is the address of the adapter
// channels leave from, or "" to let the OS choose; platforms with one
// adapter ignore it.
func New(string) (drivers.Host, error) {
	return &darwinHost{channels: iobtchannel.Host{Name: "L2CAP", Prefix: "darwin-"}}, nil
}

// aapPSM is the Apple Accessory Protocol channel AirPods and Beats use.
const aapPSM = 0x1001

// aapRefusal is why macOS will not open the AAP channel.
const aapRefusal = "macOS does not permit third-party apps to open the Apple audio control channel (PSM 0x1001)"

// Unavailable reports the AAP channel on macOS 27 and later, which refuse
// it to third-party apps, and on any macOS that has refused it already.
func (h *darwinHost) Unavailable() []protocol.UnavailableChannel {
	if !h.aapRefused.Load() && macOSMajor() < 27 {
		return nil
	}
	return []protocol.UnavailableChannel{{Channel: protocol.PermissionL2CAP, PSM: aapPSM, Reason: aapRefusal}}
}

// macOSMajor returns the major macOS version, or 0 when unknown.
func macOSMajor() int {
	version, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return 0
	}
	major, _, _ := strings.Cut(version, ".")
	n, _ := strconv.Atoi(major)
	return n
}
func (h *darwinHost) OpenL2CAP(ctx context.Context, deviceID string, psm uint16) (string, error) {
	address, err := iobtchannel.Address(deviceID)
	if err != nil {
		return "", err
	}
	id, code, err := h.channels.OpenL2CAP(ctx, address, psm)
	// Apple's public IOBluetooth API reaches the paired device but rejects
	// the reserved Apple Accessory Protocol channel used by AirPods and Beats.
	if psm == aapPSM && code == ioreturn.Error {
		h.aapRefused.Store(true)
		return "", domain.NewError(domain.CodeUnsupported, aapRefusal)
	}
	return id, err
}

func (h *darwinHost) ReadL2CAP(ctx context.Context, channelID string, max int) ([]byte, error) {
	return h.channels.Read(ctx, channelID, max)
}

func (h *darwinHost) WriteL2CAP(ctx context.Context, channelID string, data []byte) (int, error) {
	return h.channels.Write(ctx, channelID, data)
}

func (h *darwinHost) CloseL2CAP(ctx context.Context, channelID string) error {
	return h.channels.Close(ctx, channelID)
}
