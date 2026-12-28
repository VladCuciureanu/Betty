//go:build linux

package btsock

import (
	"context"
	"errors"

	"golang.org/x/sys/unix"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Error classifies a Bluetooth socket failure during operation, such as
// "connect RFCOMM service", the way the Windows hosts classify Winsock
// errors. Errors that already carry a code are kept, and a cancellation
// stays a bare context error, for the caller to classify.
func Error(operation string, err error) error {
	if err == nil {
		return nil
	}
	var typed *domain.Error
	if errors.As(err, &typed) || errors.Is(err, context.Canceled) {
		return err
	}
	code := domain.CodeUnavailable
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, unix.ETIMEDOUT):
		code = domain.CodeTimeout
	case errors.Is(err, unix.EPERM), errors.Is(err, unix.EACCES):
		return domain.NewError(domain.CodePermission, "%s requires Bluetooth socket permission", operation)
	case errors.Is(err, unix.EKEYREJECTED), errors.Is(err, unix.EBADE):
		code = domain.CodeAuthentication
	case errors.Is(err, ErrPeerClosed), errors.Is(err, unix.ECONNREFUSED), errors.Is(err, unix.ECONNRESET),
		errors.Is(err, unix.ECONNABORTED), errors.Is(err, unix.ENOTCONN), errors.Is(err, unix.EPIPE):
		code = domain.CodeDisconnected
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.EBADF), errors.Is(err, unix.EFAULT):
		// Betty passed something the kernel rejects: a bug, not the radio.
		code = domain.CodeInternal
	}
	e := domain.NewError(code, "%s: %v", operation, err)
	e.Cause = err
	return e
}
