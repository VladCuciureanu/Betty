package handles

import (
	"errors"
	"sync"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestCloseWaitsForAUseAndThenReportsItNotOpen(t *testing.T) {
	r := New[*int]("test handle", "t-")
	value := 7
	id := r.Add(&value)
	if id != "t-1" {
		t.Fatalf("id=%q", id)
	}
	started, wake := make(chan struct{}), make(chan struct{})
	var useErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		useErr = r.Use(id, func(*int) error {
			close(started)
			<-wake
			return errors.New("interrupted by close")
		})
	}()
	<-started
	released := false
	closeErr := r.Close(id, func(*int) { close(wake) }, func(*int) error {
		released = true
		return nil
	})
	wg.Wait()
	if closeErr != nil || !released {
		t.Fatalf("close err=%v released=%v", closeErr, released)
	}
	if domain.AsError(useErr).Code != domain.CodeNotFound {
		t.Fatalf("use err=%v, want not open", useErr)
	}
	if err := r.Use(id, func(*int) error { return nil }); domain.AsError(err).Code != domain.CodeNotFound || err.Error() != `test handle "t-1" is not open` {
		t.Fatalf("after close err=%v", err)
	}
}
