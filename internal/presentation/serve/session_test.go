package serve

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// stack is a radio, GATT client and adapter with one device, "Buds", that
// record what reaches them. known says whether the OS lists the device yet; a
// scan makes it known.
type stack struct {
	mu         sync.Mutex
	known      bool
	lists      int
	slowList   time.Duration // the first List takes this long
	log        []string
	pairing    chan struct{} // closed when Pair starts
	finishPair chan struct{} // Pair returns once this is closed
	panicOnce  bool
	changes    []domain.AdapterChange
}

func (s *stack) buds() []domain.Device {
	const address = "AA:BB:CC:DD:EE:02"
	return []domain.Device{{ID: "os:buds", Name: "Buds", Endpoints: []domain.Endpoint{{ID: address, Address: address, Transport: domain.TransportBLE}}}}
}

func (s *stack) record(entry string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = append(s.log, entry)
}

func (s *stack) entries() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.log, ",")
}

func (s *stack) List(context.Context) ([]domain.Device, error) {
	s.mu.Lock()
	s.lists++
	first, known := s.lists == 1, s.known
	s.mu.Unlock()
	if first {
		time.Sleep(s.slowList)
	}
	if !known {
		return nil, nil
	}
	return s.buds(), nil
}

func (s *stack) Pair(context.Context, domain.Device) error {
	s.record("pair starts")
	close(s.pairing)
	<-s.finishPair
	s.record("pair ends")
	return nil
}

func (s *stack) Read(context.Context, string, string) ([]byte, error) {
	s.mu.Lock()
	boom := s.panicOnce
	s.panicOnce = false
	s.mu.Unlock()
	if boom {
		panic("boom")
	}
	s.record("read")
	return []byte{50}, nil
}

func (s *stack) Write(_ context.Context, _, _ string, value []byte, _ bool) error {
	s.record("write " + string(value))
	return nil
}

func (s *stack) Adapters(context.Context) ([]domain.Adapter, error) { return nil, nil }

func (s *stack) SetAdapter(_ context.Context, change domain.AdapterChange) (domain.Adapter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes = append(s.changes, change)
	return domain.Adapter{ID: "adapter"}, nil
}

// radio and gatt pick the stack's methods where the two interfaces share a
// name.
type radio struct{ *stack }

func (r radio) Scan(context.Context) ([]domain.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.known = true
	return r.buds(), nil
}
func (r radio) Capabilities() domain.Capabilities               { return domain.Capabilities{} }
func (r radio) Unpair(context.Context, domain.Device) error     { return nil }
func (r radio) Connect(context.Context, domain.Device) error    { return nil }
func (r radio) Disconnect(context.Context, domain.Device) error { return nil }

type gatt struct {
	app.GATT
	stack *stack
}

func (g gatt) Scan(context.Context) ([]domain.Device, error) { return nil, nil }
func (g gatt) Read(ctx context.Context, address, spec string) ([]byte, error) {
	return g.stack.Read(ctx, address, spec)
}
func (g gatt) Write(ctx context.Context, address, spec string, value []byte, response bool) error {
	return g.stack.Write(ctx, address, spec, value, response)
}

// serve runs a session on s and returns a function that sends it a request,
// its output, and a function that interrupts it and waits for its end.
func serve(t *testing.T, s *stack) (send func(id, method string, params map[string]any), out *syncBuffer, interrupt func()) {
	t.Helper()
	in, requests := io.Pipe()
	out = &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Run(ctx, app.New(app.Ports{Radio: radio{s}, GATT: gatt{stack: s}, Adapters: s}), Options{In: in, Out: out, Timeout: 5 * time.Second, Interval: time.Hour})
	}()
	interrupt = func() {
		t.Helper()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("an interrupt did not end the session while stdin was open")
		}
	}
	send = func(id, method string, params map[string]any) {
		line, err := json.Marshal(map[string]any{"schema_version": 1, "type": "request", "id": id, "method": method, "params": params})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := requests.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	return send, out, interrupt
}

func waitFor(t *testing.T, what string, reached func() bool) {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); !reached(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %s", what)
		}
	}
}

func answered(out *syncBuffer, id string) func() bool {
	return func() bool { return strings.Contains(out.String(), `"type":"response","id":"`+id+`"`) }
}

// The first request resolves its device by a scan, after which the OS knows
// it, so the second would resolve to something else.
func TestARequestWaitsForTheOneThatDiscoversItsDevice(t *testing.T) {
	s := &stack{pairing: make(chan struct{}), finishPair: make(chan struct{})}
	send, out, interrupt := serve(t, s)
	send("1", "pair", map[string]any{"device": "Buds"})
	<-s.pairing
	send("2", "gatt.read", map[string]any{"device": "buds", "characteristic": "2a19"})
	time.Sleep(50 * time.Millisecond) // time for the read to overtake
	close(s.finishPair)
	waitFor(t, "answer to the read", answered(out, "2"))
	interrupt()
	if got := s.entries(); got != "pair starts,pair ends,read" {
		t.Fatalf("operations overlapped: %s", got)
	}
}

func TestRequestsForADeviceRunInArrivalOrder(t *testing.T) {
	s := &stack{known: true, slowList: 50 * time.Millisecond}
	send, out, interrupt := serve(t, s)
	send("1", "gatt.write", map[string]any{"device": "Buds", "characteristic": "2a19", "data": "41"})
	time.Sleep(5 * time.Millisecond)
	send("2", "gatt.write", map[string]any{"device": "Buds", "characteristic": "2a19", "data": "42"})
	waitFor(t, "answer to the first write", answered(out, "1"))
	waitFor(t, "answer to the second write", answered(out, "2"))
	interrupt()
	if got := s.entries(); got != "write A,write B" {
		t.Fatalf("writes ran out of order: %s", got)
	}
}

// Giving up a place must not let those behind it overtake those ahead.
func TestACancelledRequestKeepsTheOrder(t *testing.T) {
	s := &stack{known: true, pairing: make(chan struct{}), finishPair: make(chan struct{})}
	send, out, interrupt := serve(t, s)
	send("1", "pair", map[string]any{"device": "Buds"})
	<-s.pairing
	send("2", "gatt.write", map[string]any{"device": "Buds", "characteristic": "2a19", "data": "41"})
	send("3", "gatt.write", map[string]any{"device": "Buds", "characteristic": "2a19", "data": "42"})
	send("4", "cancel", map[string]any{"request": "2"})
	waitFor(t, "answer to the cancelled write", answered(out, "2"))
	time.Sleep(20 * time.Millisecond)
	close(s.finishPair)
	waitFor(t, "answer to the last write", answered(out, "3"))
	interrupt()
	if got := s.entries(); got != "pair starts,pair ends,write B" {
		t.Fatalf("got %s", got)
	}
}

func TestAPanicInASubscriptionFreesItsDevice(t *testing.T) {
	s := &stack{known: true, panicOnce: true}
	send, out, interrupt := serve(t, s)
	send("1", "subscribe", map[string]any{"device": "Buds", "property": "battery"})
	waitFor(t, "answer to the subscription", answered(out, "1"))
	send("2", "gatt.read", map[string]any{"device": "Buds", "characteristic": "2a19", "timeout_ms": 1000})
	waitFor(t, "answer to the read", answered(out, "2"))
	interrupt()
	if s.entries() != "read" {
		t.Fatalf("the device stayed busy: %s", out.String())
	}
}

func TestNullDoesNotTurnTheAdapterOff(t *testing.T) {
	s := &stack{}
	send, out, interrupt := serve(t, s)
	send("1", "adapter.set", map[string]any{"setting": "power", "value": nil})
	waitFor(t, "answer", answered(out, "1"))
	interrupt()
	if len(s.changes) != 0 || !strings.Contains(out.String(), `"code":"usage"`) {
		t.Fatalf("changes=%v output=%s", s.changes, out.String())
	}
}
