package cli

import "github.com/vladcuciureanu/betty/internal/domain"

// exitCode maps err to the process exit status. A nil error exits 0.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	switch domain.AsError(err).Code {
	case domain.CodeUsage:
		return 2
	case domain.CodeNotFound:
		return 3
	case domain.CodeAmbiguous:
		return 4
	case domain.CodeUnsupported, domain.CodeDriverRequired:
		return 5
	case domain.CodePermission:
		return 6
	case domain.CodeUnavailable, domain.CodeDisconnected:
		return 7
	case domain.CodeAuthentication, domain.CodeInteraction:
		return 8
	case domain.CodeTimeout:
		return 9
	case domain.CodeCanceled:
		// The shell convention for termination by SIGINT.
		return 130
	default:
		return 1
	}
}
