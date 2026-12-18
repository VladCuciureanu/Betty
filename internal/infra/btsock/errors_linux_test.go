//go:build linux

package btsock

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestSocketErrorsCarryTheCodeOfWhatWentWrong(t *testing.T) {
	for _, test := range []struct {
		err  error
		want domain.ErrorCode
	}{
		{unix.EHOSTDOWN, domain.CodeUnavailable},
		{unix.ETIMEDOUT, domain.CodeTimeout},
		{context.DeadlineExceeded, domain.CodeTimeout},
		{unix.EACCES, domain.CodePermission},
		{unix.ECONNREFUSED, domain.CodeDisconnected},
		{fmt.Errorf("read: %w", unix.ECONNRESET), domain.CodeDisconnected},
		{ErrPeerClosed, domain.CodeDisconnected},
		{unix.EKEYREJECTED, domain.CodeAuthentication},
		{unix.EINVAL, domain.CodeInternal},
	} {
		if got := domain.AsError(Error("connect", test.err)).Code; got != test.want {
			t.Errorf("%v: code %s, want %s", test.err, got, test.want)
		}
	}
}

func TestSocketErrorsKeepCodesAndCancellation(t *testing.T) {
	typed := domain.NewError(domain.CodeNotFound, "no such channel")
	if Error("read", typed) != error(typed) {
		t.Fatal("a coded error was reclassified")
	}
	if err := Error("read", context.Canceled); !errors.Is(err, context.Canceled) || errors.As(err, new(*domain.Error)) {
		t.Fatalf("a cancellation was classified: %v", err)
	}
	if Error("read", nil) != nil {
		t.Fatal("nil became an error")
	}
}
