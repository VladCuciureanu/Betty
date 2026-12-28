package input

import (
	"context"
	"errors"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// WithDeadlineHint returns err with hint added to its message when it is a
// request that ran out of time, so each front end can say how to allow
// longer in its own terms. Other errors are returned as they are.
func WithDeadlineHint(err error, hint string) error {
	e := domain.AsError(err)
	if e == nil || e.Code != domain.CodeTimeout || !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	hinted := *e
	hinted.Message += "; " + hint
	return &hinted
}
