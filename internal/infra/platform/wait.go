package platform

import (
	"context"
	"errors"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// disconnectSettle is how long a disconnected device must stay disconnected
// before a disconnect reports success, on every OS. AirPods that are being
// worn reconnect right after their link closes.
const disconnectSettle = 2 * time.Second

// errReverted means the state was reached and then lost within the settle
// time.
var errReverted = errors.New("state reverted")

// waitForState polls state every interval until it equals desired, and then,
// for settle more, until it is still desired at the end. It returns
// errReverted if the state changes back within settle, state's error if
// reading it fails, and ctx's error if ctx ends first. A deadline that passes
// while the state still holds is a success: the operation worked, there was
// only no time left to watch it.
func waitForState(ctx context.Context, state func() (bool, error), desired bool, settle, interval time.Duration) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var reached time.Time
	for {
		current, err := state()
		if err != nil {
			return err
		}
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

// settleFor is how long the result of operation must hold before it counts.
func settleFor(operation string) time.Duration {
	if operation == "disconnect" {
		return disconnectSettle
	}
	return 0
}

// reverted explains a disconnect that didn't hold; hint says how to keep
// the device away on this OS.
func reverted(name, hint string) error {
	return domain.NewError(domain.CodeInteraction, "%s reconnected right after disconnecting, as AirPods do while worn; %s", name, hint)
}
