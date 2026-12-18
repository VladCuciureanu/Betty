package main

import "testing"

// withValidation sets whether controls are exposed, for one test.
func withValidation(t *testing.T, enabled bool) {
	t.Helper()
	previous := validateControls
	validateControls = enabled
	t.Cleanup(func() { validateControls = previous })
}
