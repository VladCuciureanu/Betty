package drivers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestHostCallsThatRunOutOfTimeTellTheDriverSo(t *testing.T) {
	for _, test := range []struct {
		err  error
		want domain.ErrorCode
	}{
		{context.DeadlineExceeded, domain.CodeTimeout},
		{context.Canceled, domain.CodeCanceled},
		{domain.NewError(domain.CodeDisconnected, "gone"), domain.CodeDisconnected},
		{errors.New("bug"), domain.CodeInternal},
	} {
		if got := domain.AsError(hostCallError(test.err)).Code; got != test.want {
			t.Errorf("%v: code %s, want %s", test.err, got, test.want)
		}
	}
}

func TestInstallingSomethingThatIsNotADriverIsAUsageError(t *testing.T) {
	notADriver := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(notADriver, []byte("#!/bin/sh\necho hello\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{notADriver, filepath.Join(t.TempDir(), "missing")} {
		_, err := NewAt(t.TempDir()).Install(context.Background(), path)
		if e := domain.AsError(err); e == nil || e.Code != domain.CodeUsage {
			t.Errorf("%s: %v", filepath.Base(path), err)
		}
	}
}
