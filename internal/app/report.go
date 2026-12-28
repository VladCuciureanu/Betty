package app

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Reporter receives what a use case has to say besides its result: warnings
// about problems that did not stop it, and diagnostics.
type Reporter interface {
	Warn(format string, args ...any)
	Debugf(format string, args ...any)
}

type reporterKey struct{}

// WithReporter returns ctx carrying r, which use cases run with ctx report
// to. Each bt serve request carries its own.
func WithReporter(ctx context.Context, r Reporter) context.Context {
	return context.WithValue(ctx, reporterKey{}, r)
}

// ReporterFrom returns the reporter ctx carries, or one that discards
// everything.
func ReporterFrom(ctx context.Context) Reporter {
	if r, ok := ctx.Value(reporterKey{}).(Reporter); ok {
		return r
	}
	return discard{}
}

type discard struct{}

func (discard) Warn(string, ...any)   {}
func (discard) Debugf(string, ...any) {}

// ClassifyContextError turns a bare context error into a timeout or
// cancellation error. Errors that already carry a code are kept. A timeout
// keeps context.DeadlineExceeded as its cause, so a presentation can say how
// to allow longer.
func ClassifyContextError(err error, interrupted context.Context, timeout time.Duration) error {
	if err == nil || domain.AsError(err).Code != domain.CodeInternal {
		return err
	}
	if interrupted.Err() != nil || errors.Is(err, context.Canceled) {
		e := domain.NewError(domain.CodeCanceled, "interrupted")
		e.Cause = err
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		e := domain.NewError(domain.CodeTimeout, "timed out after %s", timeout)
		e.Cause = err
		return e
	}
	return err
}

// Recovered turns a recovered panic into an internal error that keeps the
// stack, so a bug fails one operation instead of the whole process. Call it
// as recover's argument in a deferred function:
//
//	defer func() { if r := recover(); r != nil { err = app.Recovered(r) } }()
func Recovered(value any) error {
	e := domain.NewError(domain.CodeInternal, "internal error: %v", value)
	e.Cause = &panicError{value: value, stack: debug.Stack()}
	return e
}

// panicError keeps what a panic carried and where it happened.
type panicError struct {
	value any
	stack []byte
}

func (p *panicError) Error() string { return fmt.Sprintf("panic: %v\n%s", p.value, p.stack) }
