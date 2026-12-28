package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// knownDevices is a radio that knows one device and does nothing else.
type knownDevices struct{ app.Radio }

func (knownDevices) List(context.Context) ([]domain.Device, error) {
	return []domain.Device{{ID: "os:buds", Name: "Buds", Endpoints: []domain.Endpoint{{ID: "AA:BB:CC:DD:EE:01", Address: "AA:BB:CC:DD:EE:01", Transport: domain.TransportOS}}}}, nil
}

func TestQueriesForOneDeviceShareItsQueue(t *testing.T) {
	s := &session{service: app.New(app.Ports{Radio: knownDevices{}}), queues: map[string]*turn{}}
	release, err := s.queue(context.Background(), "Buds", s.lineUp(queryQueue("Buds")))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.queue(ctx, "aa:bb:cc:dd:ee:01", s.lineUp(queryQueue("aa:bb:cc:dd:ee:01"))); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the address ran beside the name: err=%v", err)
	}
	other, err := s.queue(context.Background(), "Speaker", s.lineUp(queryQueue("Speaker")))
	if err != nil {
		t.Fatalf("another device waited: %v", err)
	}
	other()
	release()
	// The place given up while waiting leaves in the background.
	for deadline := time.Now().Add(5 * time.Second); s.waiting() > 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if s.waiting() != 0 {
		t.Fatalf("idle queues were kept: %v", s.queues)
	}
}

// bleSensor is a radio that knows one BLE device.
type bleSensor struct{ app.Radio }

func (bleSensor) List(context.Context) ([]domain.Device, error) {
	return []domain.Device{{ID: "ble:sensor", Name: "Sensor", Endpoints: []domain.Endpoint{{ID: "AA:BB:CC:DD:EE:02", Address: "AA:BB:CC:DD:EE:02", Transport: domain.TransportBLE}}}}, nil
}

// silentGATT never answers a read.
type silentGATT struct{ app.GATT }

func (silentGATT) Read(ctx context.Context, _, _ string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestASubscriptionsReadsUseItsTimeout(t *testing.T) {
	var out syncBuffer
	s := &session{service: app.New(app.Ports{Radio: bleSensor{}, GATT: silentGATT{}}), options: Options{Timeout: time.Hour, Debugf: func(string, ...any) {}}, encoder: json.NewEncoder(&out), queues: map[string]*turn{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, err := s.run(ctx, request{ID: "w", Method: "subscribe"}, params{Device: "Sensor", Property: "battery", TimeoutMS: 30, IntervalMS: 5}, nil)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "timed out after 30ms") {
		if time.Now().After(deadline) {
			t.Fatalf("no read timed out after timeout_ms: %s", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (s *session) waiting() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queues)
}
