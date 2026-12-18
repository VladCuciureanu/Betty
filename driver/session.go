package driver

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
)

// Session implements the sequential duplex JSON protocol used by a driver process.
// A driver receives a Betty request, may make host calls while handling it, and
// finishes by sending one response with the same request ID.
type Session struct {
	decoder *json.Decoder
	encoder *json.Encoder
	nextID  uint64
	// host is what the current request says about the host.
	host *HostInfo
}

// Unavailable reports why the host cannot open channel (a permission name,
// such as PermissionL2CAP) and, for L2CAP, psm. ok is false when the host
// listed no reason, which includes hosts too old to say: the channel may
// still fail to open.
func (s *Session) Unavailable(channel string, psm uint16) (reason string, ok bool) {
	if s == nil || s.host == nil {
		return "", false
	}
	for _, u := range s.host.Unavailable {
		if u.Covers(channel, psm) {
			return u.Reason, true
		}
	}
	return "", false
}

// NewSession returns a session that reads Betty's messages from input and
// writes the driver's to output. Serve makes one; build your own to test a
// handler against a fake host.
func NewSession(input io.Reader, output io.Writer) *Session {
	return &Session{decoder: json.NewDecoder(input), encoder: json.NewEncoder(output)}
}

// receive reads the next request.
func (s *Session) receive() (Request, error) {
	var request Request
	err := s.decoder.Decode(&request)
	return request, err
}

// respond answers the current request. Serve calls it exactly once per
// request, as the protocol requires; handlers return their result instead.
func (s *Session) respond(response Response) error {
	response.Protocol = Version
	response.Type = TypeResponse
	return s.encoder.Encode(response)
}

// CallHost makes the host call method with params and decodes its result
// into result, which may be nil. The typed methods, such as OpenL2CAP, wrap
// it; call it directly only for a host method the SDK does not wrap yet.
func (s *Session) CallHost(method string, params, result any) error {
	s.nextID++
	id := "host-" + strconv.FormatUint(s.nextID, 10)
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if err = s.encoder.Encode(Message{Protocol: Version, Type: TypeHostRequest, ID: id, Method: method, Params: raw}); err != nil {
		return err
	}
	var response Message
	if err = s.decoder.Decode(&response); err != nil {
		return err
	}
	if response.Type != TypeHostResponse || response.ID != id {
		return fmt.Errorf("unexpected host response %q for %q", response.ID, id)
	}
	if response.Error != "" {
		return &RemoteError{Code: response.ErrorCode, Message: "host: " + response.Error, Details: response.Details}
	}
	if result == nil || len(response.Result) == 0 {
		return nil
	}
	return json.Unmarshal(response.Result, result)
}
