// Package serve implements bt serve: newline-delimited JSON requests on
// stdin, answered on stdout until stdin closes. docs/design/bt-serve.md
// describes the protocol.
package serve

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/presentation/input"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"github.com/vladcuciureanu/betty/internal/presentation/ops"
)

// Help is bt help serve's description of the protocol.
var Help = `Requests are JSON lines on stdin; responses and events are JSON lines on
stdout. Every message has "schema_version": 1 and a "type":

  {"schema_version":1,"type":"request","id":"1","method":"get","params":{"device":"headphones","property":"battery"}}
  {"schema_version":1,"type":"response","id":"1","data":{...}}

` + wrap("Methods: "+strings.Join(methods(), ", ")+", subscribe and cancel. Requests run concurrently; operations on one device run one at a time. subscribe sends events with the request's ID until cancel or the end of the session. Pairing never prompts. The session ends when stdin closes. See docs/design/bt-serve.md.", 76)

// methods lists the operations a request can name.
func methods() []string {
	var names []string
	for _, op := range ops.Table {
		if !op.Local && !op.Stream {
			names = append(names, op.Name)
		}
	}
	return names
}

// wrap breaks text into lines of at most width characters.
func wrap(text string, width int) string {
	var b strings.Builder
	column := 0
	for _, word := range strings.Fields(text) {
		if column > 0 && column+1+len(word) > width {
			b.WriteByte('\n')
			column = 0
		} else if column > 0 {
			b.WriteByte(' ')
			column++
		}
		b.WriteString(word)
		column += len(word)
	}
	return b.String()
}

// timeoutHint tells apps how to give a request longer.
const timeoutHint = "set timeout_ms to allow longer"

// maxLine bounds one request line.
const maxLine = 1 << 20

// Options configure a session.
type Options struct {
	In  io.Reader
	Out io.Writer
	// Debugf reports diagnostics.
	Debugf func(format string, args ...any)
	// Timeout bounds each request that sets no timeout_ms.
	Timeout time.Duration
	// Interval paces subscriptions that poll and set no interval_ms.
	Interval time.Duration
}

type request struct {
	SchemaVersion int             `json:"schema_version"`
	Type          string          `json:"type"`
	ID            string          `json:"id"`
	Method        string          `json:"method"`
	Params        json.RawMessage `json:"params"`
}

type params struct {
	Device          string          `json:"device"`
	Property        string          `json:"property"`
	Value           json.RawMessage `json:"value"`
	All             bool            `json:"all"`
	Service         string          `json:"service"`
	Characteristic  string          `json:"characteristic"`
	Descriptor      string          `json:"descriptor"`
	Data            string          `json:"data"`
	WithoutResponse bool            `json:"without_response"`
	Setting         string          `json:"setting"`
	Devices         bool            `json:"devices"`
	Request         string          `json:"request"`
	TimeoutMS       int             `json:"timeout_ms"`
	IntervalMS      int             `json:"interval_ms"`
}

type message struct {
	SchemaVersion int            `json:"schema_version"`
	Type          string         `json:"type"`
	ID            string         `json:"id"`
	Data          any            `json:"data,omitempty"`
	Error         *jsonapi.Error `json:"error,omitempty"`
	Warnings      []string       `json:"warnings,omitempty"`
}

type session struct {
	service *app.Service
	options Options

	writeMu sync.Mutex
	encoder *json.Encoder

	mu       sync.Mutex
	requests map[string]context.CancelFunc
	queues   map[string]*deviceQueue
	running  sync.WaitGroup
}

// Run answers requests from options.In until it closes or ctx ends.
func Run(ctx context.Context, service *app.Service, options Options) error {
	if options.In == nil {
		return domain.NewError(domain.CodeUsage, "bt serve needs requests on stdin")
	}
	if options.Debugf == nil {
		options.Debugf = func(string, ...any) {}
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &session{service: service, options: options, encoder: json.NewEncoder(options.Out), requests: map[string]context.CancelFunc{}, queues: map[string]*deviceQueue{}}
	defer func() {
		cancel()
		s.running.Wait()
	}()
	lines := bufio.NewReaderSize(options.In, 64<<10)
	for {
		line, err := readLine(lines)
		if len(bytes.TrimSpace(line)) > 0 {
			var r request
			if decodeErr := json.Unmarshal(line, &r); decodeErr != nil || r.SchemaVersion != 1 || r.Type != "request" || r.ID == "" || r.Method == "" {
				// Answer the line, with its ID when it has one, and keep
				// serving: one bad line must not end every subscription.
				s.write(message{Type: "response", ID: r.ID, Error: jsonapi.FromError(domain.NewError(domain.CodeUsage, "invalid request line; each line must be a JSON request with schema_version 1, type, id and method"))})
			} else {
				s.start(ctx, r)
			}
		}
		if errors.Is(err, io.EOF) || ctx.Err() != nil {
			return nil
		}
		if err != nil {
			s.write(message{Type: "response", Error: jsonapi.FromError(domain.NewError(domain.CodeUsage, "%v", err))})
			return nil
		}
	}
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxLine {
			return nil, errors.New("a request line is longer than 1 MiB")
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}

func (s *session) write(m message) {
	m.SchemaVersion = jsonapi.SchemaVersion
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.encoder.Encode(m)
}

// start runs r within the session context, or answers it at once.
func (s *session) start(sessionCtx context.Context, r request) {
	var p params
	if len(r.Params) > 0 {
		if err := json.Unmarshal(r.Params, &p); err != nil {
			s.write(message{Type: "response", ID: r.ID, Error: jsonapi.FromError(domain.NewError(domain.CodeUsage, "invalid params: %v", err))})
			return
		}
	}
	if r.Method == "cancel" {
		s.mu.Lock()
		stop, ok := s.requests[p.Request]
		s.mu.Unlock()
		if !ok {
			s.write(message{Type: "response", ID: r.ID, Error: jsonapi.FromError(domain.NewError(domain.CodeUsage, "no running request %q", p.Request))})
			return
		}
		stop()
		s.write(message{Type: "response", ID: r.ID, Data: map[string]bool{"cancelled": true}})
		return
	}
	ctx, cancel := context.WithCancel(sessionCtx)
	s.mu.Lock()
	if _, busy := s.requests[r.ID]; busy {
		s.mu.Unlock()
		cancel()
		s.write(message{Type: "response", ID: r.ID, Error: jsonapi.FromError(domain.NewError(domain.CodeUsage, "request ID %q is still in use", r.ID))})
		return
	}
	s.requests[r.ID] = cancel
	s.mu.Unlock()
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		defer func() {
			s.mu.Lock()
			delete(s.requests, r.ID)
			s.mu.Unlock()
			cancel()
		}()
		data, warnings, err := s.guard(ctx, r, p)
		response := message{Type: "response", ID: r.ID, Data: data, Warnings: warnings}
		if err != nil {
			response.Data, response.Error = nil, jsonapi.FromError(input.WithDeadlineHint(err, timeoutHint))
		}
		s.write(response)
	}()
}

// reporter collects one request's warnings. A subscription sends each
// warning as an event instead.
type reporter struct {
	mu       sync.Mutex
	warnings []string
	event    func(any)
	debugf   func(string, ...any)
}

func (r *reporter) Warn(format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if r.event != nil {
		r.event(jsonapi.Warning(text))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, text)
}

func (r *reporter) Debugf(format string, args ...any) { r.debugf(format, args...) }

// guard runs a request so that a bug fails only that request, never the
// session other requests and subscriptions share.
func (s *session) guard(ctx context.Context, r request, p params) (data any, warnings []string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			data, warnings, err = nil, nil, app.Recovered(recovered)
			s.options.Debugf("request %s: %v", r.ID, errors.Unwrap(err))
		}
	}()
	return s.run(ctx, r, p)
}

func (s *session) run(ctx context.Context, r request, p params) (any, []string, error) {
	call, err := s.plan(r.Method, p)
	if err != nil {
		return nil, nil, err
	}
	report := &reporter{debugf: s.options.Debugf}
	emit := func(data any) { s.write(message{Type: "event", ID: r.ID, Data: data}) }
	if call.stream {
		report.event = emit
	}
	ctx = app.WithReporter(ctx, report)
	parent, timeout := ctx, s.options.Timeout
	if p.TimeoutMS > 0 {
		timeout = time.Duration(p.TimeoutMS) * time.Millisecond
	}
	// A subscription has no deadline: its timeout bounds each read.
	readTimeout := timeout
	if call.stream {
		timeout = 0
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if call.device != "" && !call.stream {
		release, err := s.queue(ctx, call.device)
		if err != nil {
			return nil, nil, app.ClassifyContextError(err, parent, timeout)
		}
		defer release()
	}
	interval := s.options.Interval
	if p.IntervalMS > 0 {
		interval = time.Duration(p.IntervalMS) * time.Millisecond
	}
	exclusive := func(ctx context.Context) (func(), error) { return s.queue(ctx, call.device) }
	data, err := call.run(ctx, callContext{emit: emit, interval: interval, readTimeout: readTimeout, exclusive: exclusive})
	if call.stream && parent.Err() != nil {
		// Cancelling a subscription is how it ends.
		err = nil
	}
	report.mu.Lock()
	defer report.mu.Unlock()
	return data, report.warnings, app.ClassifyContextError(err, parent, timeout)
}

// deviceQueue lets one request at a time work on a device. users counts
// the requests holding or waiting for it, so an idle queue is dropped.
type deviceQueue struct {
	slot  chan struct{}
	users int
}

// queue waits until no other request is working on the device, so a
// Bluetooth stack never sees two operations on one device at once. Queries
// that name the same known device share its queue.
func (s *session) queue(ctx context.Context, device string) (func(), error) {
	key := s.service.DeviceKey(ctx, device)
	s.mu.Lock()
	q, ok := s.queues[key]
	if !ok {
		q = &deviceQueue{slot: make(chan struct{}, 1)}
		s.queues[key] = q
	}
	q.users++
	s.mu.Unlock()
	leave := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if q.users--; q.users == 0 {
			delete(s.queues, key)
		}
	}
	select {
	case q.slot <- struct{}{}:
		return func() {
			<-q.slot
			leave()
		}, nil
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}

// callContext is what a request's call needs besides its context.
type callContext struct {
	emit        func(any)
	interval    time.Duration
	readTimeout time.Duration
	// exclusive holds the request's device queue, for a subscription's
	// reads.
	exclusive func(context.Context) (func(), error)
}

// call is the use case a request runs.
type call struct {
	run func(context.Context, callContext) (any, error)
	// device is the device query the request works on, for its queue.
	device string
	// stream marks a subscription, which runs until cancelled.
	stream bool
}

// plan returns the call for method, or a usage error.
func (s *session) plan(method string, p params) (call, error) {
	if p.WithoutResponse && method != "gatt.write" {
		return call{}, domain.NewError(domain.CodeUsage, "without_response applies only to gatt.write")
	}
	if p.All && method != "get" {
		return call{}, domain.NewError(domain.CodeUsage, "all applies only to get")
	}
	op := ops.Find(method)
	if method == "subscribe" {
		switch {
		case p.Devices:
			op = ops.Find("devices.watch")
		case p.Device != "" && p.Characteristic != "":
			op = ops.Find("gatt.watch")
		case p.Device != "" && p.Property != "":
			op = ops.Find("watch")
		default:
			return call{}, domain.NewError(domain.CodeUsage, "subscribe needs device and property, device and characteristic, or devices: true")
		}
	} else if op == nil || op.Local || op.Stream {
		return call{}, domain.NewError(domain.CodeUsage, "unknown method %q; see bt help serve", method)
	}
	a := ops.Args{
		Device: p.Device, Property: p.Property, Value: jsonText(p.Value), Setting: p.Setting,
		Service: p.Service, Characteristic: p.Characteristic, Descriptor: p.Descriptor, Data: p.Data,
		All: p.All, WithoutResponse: p.WithoutResponse,
	}
	if b, err := booleanValue(p.Value); err == nil && method == "adapter.set" {
		a.Value = map[bool]string{true: "on", false: "off"}[b]
	}
	if missing := op.Required(a); len(missing) > 0 {
		return call{}, domain.NewError(domain.CodeUsage, "%s needs %s", method, strings.Join(op.Needs(a), " and "))
	}
	return call{stream: op.Stream, device: op.Device(a), run: func(ctx context.Context, c callContext) (any, error) {
		env := ops.Env{
			Emit:     func(r ops.Result) error { c.emit(r.JSON()); return nil },
			Interval: c.interval, ReadTimeout: c.readTimeout, Exclusive: c.exclusive, DeadlineHint: timeoutHint,
		}
		result, err := op.Run(ctx, s.service, a, env)
		if result == nil {
			return nil, err
		}
		return result.JSON(), err
	}}, nil
}

// jsonText turns a JSON value into the text the CLI would take: a string's
// contents, or any other value as written.
func jsonText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return strings.TrimSpace(string(raw))
}

func booleanValue(raw json.RawMessage) (bool, error) {
	var b bool
	err := json.Unmarshal(raw, &b)
	return b, err
}
