package cli

import (
	"testing"

	"github.com/vladcuciureanu/betty/internal/domain"
)

func TestExitCodesAreStable(t *testing.T) {
	cases := map[domain.ErrorCode]int{domain.CodeUsage: 2, domain.CodeNotFound: 3, domain.CodeAmbiguous: 4, domain.CodeUnsupported: 5, domain.CodeDriverRequired: 5, domain.CodePermission: 6, domain.CodeUnavailable: 7, domain.CodeDisconnected: 7, domain.CodeAuthentication: 8, domain.CodeInteraction: 8, domain.CodeTimeout: 9}
	for code, want := range cases {
		if got := exitCode(domain.NewError(code, "test")); got != want {
			t.Errorf("%s: got %d want %d", code, got, want)
		}
	}
}
