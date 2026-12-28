//go:build darwin

package iobtchannel

import (
	"context"
	"strings"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/ioreturn"
)

func TestFailuresNameTheChannelKindAndTheIOReturn(t *testing.T) {
	err := Host{Name: "L2CAP", Prefix: "darwin-"}.failure("open", ioreturn.Error)
	if !strings.Contains(err.Error(), "macOS L2CAP open failed: kIOReturnError (0xe00002bc)") {
		t.Fatalf("err=%v", err)
	}
}

func TestAChannelIDIsCheckedBeforeMacOSIsAsked(t *testing.T) {
	rfcomm := Host{Name: "RFCOMM", Prefix: "rfcomm-darwin-"}
	if _, err := rfcomm.Read(context.Background(), "darwin-1", 16); domain.AsError(err).Code != domain.CodeUsage {
		t.Fatalf("an L2CAP ID given to RFCOMM: err=%v", err)
	}
	if err := rfcomm.Close(context.Background(), "rfcomm-darwin-99999"); domain.AsError(err).Code != domain.CodeNotFound {
		t.Fatalf("closing a channel that isn't open: err=%v", err)
	}
	if _, err := Address("bluez:AA"); domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("a non-macOS device: err=%v", err)
	}
}
