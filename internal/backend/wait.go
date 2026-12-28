package backend

import (
	"context"
	"errors"
	"time"
)

// disconnectSettle is how long a disconnected device must stay disconnected
// before macOS's disconnect reports success. AirPods that are being worn
// reconnect right after their link closes.
const disconnectSettle = 2 * time.Second

// errReverted means the state was reached and then lost within the settle
// time.
var errReverted = errors.New("state reverted")

// waitForState polls state every interval until it equals desired, and then,
// for settle more, until it is still desired at the end. It returns
// errReverted if the state changes back within settle, and ctx's error if
// ctx ends first. A deadline that passes while the state still holds is a
// success: the operation worked, there was only no time left to watch it.
func waitForState(ctx context.Context, state func() bool, desired bool, settle, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var reached time.Time
	for {
		current := state()
		switch {
		case current != desired && !reached.IsZero():
			return errReverted
		case current == desired && reached.IsZero():
			reached = time.Now()
		}
		if !reached.IsZero() && time.Since(reached) >= settle {
			return nil
		}
		select {
		case <-ctx.Done():
			if !reached.IsZero() && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil
			}
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
