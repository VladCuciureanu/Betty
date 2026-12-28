package btsock

import (
	"golang.org/x/sys/unix"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Adapter is the local adapter a host's sockets leave from. The zero value
// lets the kernel choose.
type Adapter struct {
	address [6]byte
	set     bool
}

// Use makes later sockets leave from the adapter with address, as
// "AA:BB:CC:DD:EE:FF"; "" leaves the choice to the kernel.
func (a *Adapter) Use(address string) error {
	if address == "" {
		return nil
	}
	parsed, err := ParseAddress(address, "")
	if err != nil {
		return domain.NewError(domain.CodeUsage, "adapter address %q is invalid", address)
	}
	a.address, a.set = parsed, true
	return nil
}

// BindL2CAP binds an L2CAP socket to the adapter, if one was chosen.
func (a *Adapter) BindL2CAP(fd int) error {
	if !a.set {
		return nil
	}
	return Error("bind to the adapter", unix.Bind(fd, &unix.SockaddrL2{Addr: a.address}))
}

// BindRFCOMM binds an RFCOMM socket to the adapter, if one was chosen.
// toRFCOMM converts the address to the byte order RFCOMM sockets use.
func (a *Adapter) BindRFCOMM(fd int, toRFCOMM func([6]byte) [6]byte) error {
	if !a.set {
		return nil
	}
	return Error("bind to the adapter", unix.Bind(fd, &unix.SockaddrRFCOMM{Addr: toRFCOMM(a.address)}))
}
