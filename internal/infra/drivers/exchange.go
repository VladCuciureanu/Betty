package drivers

import (
	"encoding/json"
	"fmt"

	protocol "github.com/vladcuciureanu/betty/driver"
)

// exchange reads a driver's messages for one request until its response.
// Every way Betty talks to a driver — a request, a watch, a conformance
// check — differs only in these three parts.
type exchange struct {
	// next returns the driver's next message. Its io.EOF passes through, so
	// callers can tell a driver that exited from one that misbehaved.
	next func() ([]byte, error)
	// host answers a host call.
	host func(protocol.Message) error
	// event receives an event for the request; nil makes events a failure.
	event func(protocol.Response) error
}

// await returns the response to the request with requestID.
func (x exchange) await(requestID string) (protocol.Response, error) {
	for {
		raw, err := x.next()
		if err != nil {
			return protocol.Response{}, err
		}
		var header protocol.Message
		if err := json.Unmarshal(raw, &header); err != nil {
			return protocol.Response{}, fmt.Errorf("invalid message: %v", err)
		}
		switch header.Type {
		case protocol.TypeHostRequest:
			if err := x.host(header); err != nil {
				return protocol.Response{}, fmt.Errorf("write host response: %v", err)
			}
			continue
		case protocol.TypeResponse:
		case protocol.TypeEvent:
			if x.event == nil {
				return protocol.Response{}, fmt.Errorf("sent unexpected message type %q", header.Type)
			}
		default:
			return protocol.Response{}, fmt.Errorf("sent unexpected message type %q", header.Type)
		}
		if header.ID != requestID {
			return protocol.Response{}, fmt.Errorf("answered request %q instead of %q", header.ID, requestID)
		}
		var message protocol.Response
		if err := json.Unmarshal(raw, &message); err != nil {
			return protocol.Response{}, fmt.Errorf("invalid response: %v", err)
		}
		if header.Type == protocol.TypeResponse {
			return message, nil
		}
		if err := x.event(message); err != nil {
			return protocol.Response{}, err
		}
	}
}
