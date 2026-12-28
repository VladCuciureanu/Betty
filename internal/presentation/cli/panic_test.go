package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// panickingRadio is a platform whose listing has a bug.
type panickingRadio struct{ *fakeBackend }

func (panickingRadio) List(context.Context) ([]domain.Device, error) { panic("list bug") }
func (panickingRadio) Scan(context.Context) ([]domain.Device, error) { panic("scan bug") }

func TestABugIsAnInternalErrorNotACrash(t *testing.T) {
	h := newHarness()
	code := Main([]string{"--json", "list"}, nil, &h.stdout, &h.stderr, "test", fakes(panickingRadio{h.backend}, h.ble, nil))
	if code != 1 || h.errorCode(t) != domain.CodeInternal || !strings.Contains(h.stderr.String(), "list bug") {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	if strings.Contains(h.stderr.String(), "goroutine") {
		t.Fatalf("the stack trace was printed without --verbose:\n%s", h.stderr.String())
	}
}

func TestABugInAScanGoroutineIsAnInternalError(t *testing.T) {
	h := newHarness()
	h.ble.scanErr = domain.NewError(domain.CodeUnavailable, "Bluetooth is off")
	code := Main([]string{"--json", "scan"}, nil, &h.stdout, &h.stderr, "test", fakes(panickingRadio{h.backend}, h.ble, nil))
	if code != 1 || h.errorCode(t) != domain.CodeInternal {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
}

func TestABugFailsOnlyItsServeRequest(t *testing.T) {
	h := newHarness()
	s := startServeOn(t, h, panickingRadio{h.backend})
	s.send(`{"schema_version":1,"type":"request","id":"1","method":"list"}`)
	if reply := s.next(); reply.ID != "1" || reply.Error == nil || reply.Error.Code != string(domain.CodeInternal) {
		t.Fatalf("reply=%+v", reply)
	}
	s.send(`{"schema_version":1,"type":"request","id":"2","method":"capabilities"}`)
	if reply := s.next(); reply.ID != "2" || reply.Error != nil {
		t.Fatalf("the session did not survive the bug: %+v", reply)
	}
	if code := s.end(); code != 0 {
		t.Fatalf("exit %d", code)
	}
}
