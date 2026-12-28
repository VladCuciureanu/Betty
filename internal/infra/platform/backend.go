package platform

import (
	"io"

	"github.com/vladcuciureanu/betty/internal/app"
)

type PairingIO struct {
	In  io.Reader
	Out io.Writer
}

// Stack is this platform's Bluetooth stack, as the application's ports.
// Each platform fills it with its own backend, so a backend that stops
// implementing a port no longer compiles.
type Stack struct {
	Radio app.Radio
	// Adapters reports and changes the local adapters.
	Adapters app.AdapterControl
	// SelectAdapter makes every later operation use the adapter id, such
	// as "hci1". It is nil on platforms with one adapter. An adapter that
	// doesn't exist fails when it is first used.
	SelectAdapter func(id string) error
}

func New(pairing PairingIO) Stack { return newPlatformStack(pairing) }
