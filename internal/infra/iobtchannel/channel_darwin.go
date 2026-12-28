//go:build darwin

package iobtchannel

/*
#cgo LDFLAGS: -framework Foundation -framework IOBluetooth
#include <stdlib.h>
#include "channel_darwin.h"
*/
import "C"

import (
	"context"
	"fmt"
	"strings"
	"unsafe"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/ioreturn"
)

// Host opens and serves one kind of channel. Name, such as "L2CAP", appears
// in errors; IDs are Prefix followed by a number.
type Host struct {
	Name   string
	Prefix string
}

// Address returns the Classic address of a macOS device ID.
func Address(deviceID string) (string, error) {
	address, ok := strings.CutPrefix(deviceID, "macos:")
	if !ok {
		return "", domain.NewError(domain.CodeUnsupported, "device %q has no macOS Classic address", deviceID)
	}
	return address, nil
}

// OpenL2CAP opens an L2CAP channel to psm on the device at address. When
// macOS refuses, code is its IOReturn and err says so.
func (h Host) OpenL2CAP(ctx context.Context, address string, psm uint16) (id string, code uint32, err error) {
	return h.open(ctx, func(code *C.int) C.longlong {
		cAddress := C.CString(address)
		defer C.free(unsafe.Pointer(cAddress))
		return C.betty_channel_open_l2cap(cAddress, C.ushort(psm), code)
	})
}

// OpenRFCOMM opens the RFCOMM channel of serviceUUID on the device at
// address, looking it up with SDP.
func (h Host) OpenRFCOMM(ctx context.Context, address, serviceUUID string) (id string, code uint32, err error) {
	return h.open(ctx, func(code *C.int) C.longlong {
		cAddress, cUUID := C.CString(address), C.CString(serviceUUID)
		defer C.free(unsafe.Pointer(cAddress))
		defer C.free(unsafe.Pointer(cUUID))
		return C.betty_channel_open_rfcomm(cAddress, cUUID, code)
	})
}

// open runs a blocking open on its own goroutine, which owns the C strings:
// when ctx ends the caller returns while the open may still read them, and
// a channel that opens after all is closed.
func (h Host) open(ctx context.Context, open func(*C.int) C.longlong) (string, uint32, error) {
	type result struct {
		id   int64
		code uint32
	}
	done := make(chan result, 1)
	go func() {
		var code C.int
		id := open(&code)
		done <- result{int64(id), uint32(code)}
	}()
	select {
	case <-ctx.Done():
		go func() {
			if r := <-done; r.id > 0 {
				C.betty_channel_close(C.longlong(r.id))
			}
		}()
		return "", 0, ctx.Err()
	case r := <-done:
		if r.code != 0 || r.id <= 0 {
			return "", r.code, h.failure("open", r.code)
		}
		return fmt.Sprintf("%s%d", h.Prefix, r.id), 0, nil
	}
}

// Read returns what has arrived on the channel, waiting for data until ctx
// ends.
func (h Host) Read(ctx context.Context, channelID string, max int) ([]byte, error) {
	id, err := h.parse(channelID)
	if err != nil {
		return nil, err
	}
	buffer := make([]byte, max)
	for {
		var code C.int
		n := int(C.betty_channel_read(C.longlong(id), unsafe.Pointer(&buffer[0]), C.int(max), C.int(200), &code))
		if code != 0 {
			return nil, h.failure("read", uint32(code))
		}
		if n > 0 {
			return buffer[:n], nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}

func (h Host) Write(_ context.Context, channelID string, data []byte) (int, error) {
	id, err := h.parse(channelID)
	if err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, nil
	}
	if code := uint32(C.betty_channel_write(C.longlong(id), unsafe.Pointer(&data[0]), C.int(len(data)))); code != 0 {
		return 0, h.failure("write", code)
	}
	return len(data), nil
}

func (h Host) Close(_ context.Context, channelID string) error {
	id, err := h.parse(channelID)
	if err != nil {
		return err
	}
	if code := uint32(C.betty_channel_close(C.longlong(id))); code != 0 {
		return h.failure("close", code)
	}
	return nil
}

func (h Host) parse(value string) (int64, error) {
	var id int64
	if _, err := fmt.Sscanf(value, h.Prefix+"%d", &id); err != nil || id < 1 {
		return 0, domain.NewError(domain.CodeUsage, "invalid %s channel %q", h.Name, value)
	}
	return id, nil
}

func (h Host) failure(operation string, code uint32) error {
	return ioreturn.Failure(h.Name, operation, code)
}
