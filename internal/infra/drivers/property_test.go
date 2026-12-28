package drivers

import (
	"context"
	"errors"
	"testing"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// A driver that matches every device, as one without match hints does,
// may answer `unsupported` for a method it doesn't implement. That is a
// decline, not a failure: the read must go on to Betty's own sources.
func TestADriverThatDeclinesAPropertyReadIsNotAFailure(t *testing.T) {
	m := newTestManager(t)
	decliner := protocol.Manifest{ID: "example/inspect-only", Name: "inspect only", Version: "1"}
	installTestDriver(t, m.root, decliner)
	t.Setenv(testDriverEnv, decliner.ID+"=declines")
	devices := []domain.Device{{ID: "trackpad", Name: "Magic Trackpad"}}
	_, handled, err := m.Property(context.Background(), devices, protocol.MethodGet, "trackpad", "battery", nil)
	var declined Declined
	if handled || !errors.As(err, &declined) || domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("handled=%v err=%#v, want Declined with code unsupported", handled, err)
	}
}

func TestADriverFailureIsReportedEvenBesideADecline(t *testing.T) {
	m := newTestManager(t)
	decliner := protocol.Manifest{ID: "example/inspect-only", Name: "inspect only", Version: "1"}
	failing := protocol.Manifest{ID: "example/headset", Name: "headset", Version: "1"}
	installTestDriver(t, m.root, decliner)
	installTestDriver(t, m.root, failing)
	t.Setenv(testDriverEnv, decliner.ID+"=declines,"+failing.ID+"=fails")
	devices := []domain.Device{{ID: "headset", Name: "Headset"}}
	_, handled, err := m.Property(context.Background(), devices, protocol.MethodGet, "headset", "battery", nil)
	if handled || domain.AsError(err).Code != domain.CodeDisconnected {
		t.Fatalf("handled=%v err=%v, want the failing driver's device_disconnected", handled, err)
	}
}

// A driver that matches the device but answers a read with nothing, as the
// SDK does when Get returns no enrichment, doesn't provide the property:
// Betty must not look for the device again with a scan.
func TestADriverThatAnswersNothingDeclines(t *testing.T) {
	m := newTestManager(t)
	quiet := protocol.Manifest{ID: "example/quiet", Name: "Quiet", Version: "1", Match: &protocol.Match{NameContains: []string{"buds"}}}
	installTestDriver(t, m.root, quiet)
	t.Setenv(testDriverEnv, quiet.ID+"=sdk")
	devices := []domain.Device{{ID: "buds", Name: "Buds"}}
	_, handled, err := m.Property(context.Background(), devices, protocol.MethodGet, "buds", "typo", nil)
	var declined Declined
	if handled || !errors.As(err, &declined) || declined.Refused || domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("handled=%v err=%#v, want Declined by silence", handled, err)
	}
}

// A driver without match hints is asked about every device, so its empty
// answer must not keep a scan from finding the device's own driver.
func TestADriverWithoutHintsThatAnswersNothingDoesNotDecline(t *testing.T) {
	m := newTestManager(t)
	quiet := protocol.Manifest{ID: "example/quiet", Name: "Quiet", Version: "1"}
	installTestDriver(t, m.root, quiet)
	t.Setenv(testDriverEnv, quiet.ID+"=sdk")
	_, handled, err := m.Property(context.Background(), []domain.Device{{ID: "buds", Name: "Buds"}}, protocol.MethodGet, "buds", "mode", nil)
	if handled || err != nil {
		t.Fatalf("handled=%v err=%v, want neither", handled, err)
	}
}
