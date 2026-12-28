//go:build linux

package btsock

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/unix"

	"github.com/vladcuciureanu/betty/internal/infra/handles"
)

// Channels tracks open sockets by ID. Every read or write holds its channel
// for as long as it runs, so Close can't close the file descriptor under it
// and let the kernel hand the same number to another socket.
type Channels struct{ open *handles.Registry[int] }

func NewChannels(kind, prefix string) *Channels {
	return &Channels{open: handles.New[int](kind+" channel", prefix)}
}

// Add registers an open socket and returns its ID.
func (c *Channels) Add(fd int) string { return c.open.Add(fd) }

// Use runs f with the channel's file descriptor while holding the channel
// open.
func (c *Channels) Use(id string, f func(fd int) error) error { return c.open.Use(id, f) }

// Close closes a channel. It wakes any read or write still using the
// channel, waits for them to return, and only then closes the descriptor.
func (c *Channels) Close(id string) error {
	return c.open.Close(id, func(fd int) { _ = unix.Shutdown(fd, unix.SHUT_RDWR) }, unix.Close)
}

// ErrPeerClosed reports a read of zero bytes: the device closed the channel.
var ErrPeerClosed = errors.New("channel closed by the device")

// Connect connects a non-blocking socket, waiting for ctx.
func Connect(ctx context.Context, fd int, address unix.Sockaddr) error {
	err := unix.Connect(fd, address)
	if err == nil {
		return nil
	}
	if !errors.Is(err, unix.EINPROGRESS) {
		return err
	}
	if err := WaitFD(ctx, fd, unix.POLLOUT); err != nil {
		return err
	}
	socketErr, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
	if err != nil {
		return err
	}
	if socketErr != 0 {
		return unix.Errno(socketErr)
	}
	return nil
}

// Read reads at most max bytes from a non-blocking socket, waiting for ctx.
// Reading zero bytes returns ErrPeerClosed.
func Read(ctx context.Context, fd, max int) ([]byte, error) {
	for {
		buffer := make([]byte, max)
		n, err := unix.Read(fd, buffer)
		if err == nil {
			if n == 0 {
				return nil, ErrPeerClosed
			}
			return buffer[:n], nil
		}
		if !errors.Is(err, unix.EAGAIN) {
			return nil, err
		}
		if err := WaitFD(ctx, fd, unix.POLLIN); err != nil {
			return nil, err
		}
	}
}

// Write writes data in one call, as one packet on a packet socket.
func Write(ctx context.Context, fd int, data []byte) (int, error) {
	for {
		n, err := unix.Write(fd, data)
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, unix.EAGAIN) {
			return 0, err
		}
		if err := WaitFD(ctx, fd, unix.POLLOUT); err != nil {
			return 0, err
		}
	}
}

// WriteAll writes all of data to a stream socket.
func WriteAll(ctx context.Context, fd int, data []byte) (int, error) {
	written := 0
	for written < len(data) {
		n, err := Write(ctx, fd, data[written:])
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// WaitFD waits until fd is ready for events or ctx ends.
func WaitFD(ctx context.Context, fd int, events int16) error {
	for {
		timeout := 200
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return context.DeadlineExceeded
			}
			// Round up: truncating a sub-millisecond remainder to 0 would
			// return before the deadline with ctx.Err() still nil, and the
			// caller would treat a still-connecting socket as ready.
			if ms := int((remaining + time.Millisecond - 1) / time.Millisecond); ms < timeout {
				timeout = ms
			}
		}
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: events}}, timeout)
		if err != nil && !errors.Is(err, unix.EINTR) {
			return err
		}
		if n > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
}
