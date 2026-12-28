package platform

import (
	"context"
	"errors"
	"testing"
	"time"
)

// states returns a state function that yields values in order, then keeps
// returning the last one.
func states(values ...bool) func() (bool, error) {
	return func() (bool, error) {
		v := values[0]
		if len(values) > 1 {
			values = values[1:]
		}
		return v, nil
	}
}

func TestWaitForStateWithoutSettleReturnsOnceReached(t *testing.T) {
	if err := waitForState(context.Background(), states(true, true, false), false, 0, time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestWaitForStateSucceedsWhenTheStateHolds(t *testing.T) {
	if err := waitForState(context.Background(), states(true, false), false, 20*time.Millisecond, time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

// AirPods that are worn reconnect right after a disconnect.
func TestWaitForStateReportsAStateThatRevertsWithinSettle(t *testing.T) {
	err := waitForState(context.Background(), states(true, false, false, true), false, time.Second, time.Millisecond)
	if !errors.Is(err, errReverted) {
		t.Fatalf("err=%v, want errReverted", err)
	}
}

func TestWaitForStateEndsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := waitForState(ctx, states(true), false, 0, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want the context's deadline", err)
	}
}

func TestWaitForStateReturnsAFailedRead(t *testing.T) {
	failed := errors.New("bus gone")
	if err := waitForState(context.Background(), func() (bool, error) { return false, failed }, true, 0, time.Millisecond); !errors.Is(err, failed) {
		t.Fatalf("err=%v", err)
	}
}

func TestWaitForStateSucceedsWhenTheDeadlinePassesWhileTheStateHolds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := waitForState(ctx, states(true, false), false, time.Minute, time.Millisecond); err != nil {
		t.Fatalf("err=%v for a disconnect that worked", err)
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if err := waitForState(cancelled, states(false), false, time.Minute, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want the cancellation", err)
	}
}
