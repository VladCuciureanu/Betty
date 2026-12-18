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
)

// Help is bt help serve's description of the protocol.
const Help = `Requests are JSON lines on stdin; responses and events are JSON lines on
stdout. Every message has "schema_version": 1 and a "type":

  {"schema_version":1,"type":"request","id":"1","method":"get","params":{"device":"headphones","property":"battery"}}
  {"schema_version":1,"type":"response","id":"1","data":{...}}

Methods: list, scan, inspect, get, set, pair, unpair, connect, disconnect,
capabilities, adapter, adapter.set, gatt.services, gatt.characteristics,
gatt.read, gatt.write, gatt.mtu, gatt.descriptors, gatt.read_descriptor,
gatt.write_descriptor, subscribe and cancel. Requests run concurrently;
operations on one device run one at a time. subscribe sends events with the
request's ID until cancel or the end of the session. Pairing never prompts.
The session ends when stdin closes. See docs/design/bt-serve.md.`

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

var required = map[string][]string{
	"inspect": {"device"}, "pair": {"device"}, "unpair": {"device"}, "connect": {"device"}, "disconnect": {"device"},
	"get": {"device", "property"}, "set": {"device", "property", "value"}, "adapter.set": {"setting", "value"},
	"gatt.services": {"device"}, "gatt.characteristics": {"device"}, "gatt.mtu": {"device"},
	"gatt.read": {"device", "characteristic"}, "gatt.descriptors": {"device", "characteristic"},
	"gatt.write": {"device", "characteristic", "data"}, "gatt.read_descriptor": {"device", "characteristic", "descriptor"},
	"gatt.write_descriptor": {"device", "characteristic", "descriptor", "data"},
}

// plan returns the call for method, or a usage error.
func (s *session) plan(method string, p params) (call, error) {
	need := func(fields ...string) error {
		for _, field := range fields {
			if field == "" {
				return domain.NewError(domain.CodeUsage, "%s needs %s", method, strings.Join(required[method], " and "))
			}
		}
		return nil
	}
	if p.WithoutResponse && method != "gatt.write" {
		return call{}, domain.NewError(domain.CodeUsage, "without_response applies only to gatt.write")
	}
	if p.All && method != "get" {
		return call{}, domain.NewError(domain.CodeUsage, "all applies only to get")
	}
	svc := s.service
	characteristic := p.Characteristic
	if p.Service != "" && characteristic != "" {
		characteristic = p.Service + "/" + characteristic
	}
	device := func(run func(context.Context, callContext) (any, error), fields ...string) (call, error) {
		return call{run: run, device: p.Device}, need(append([]string{p.Device}, fields...)...)
	}
	switch method {
	case "list":
		return call{run: func(ctx context.Context, _ callContext) (any, error) { return devices(svc.List(ctx)) }}, nil
	case "scan":
		return call{run: func(ctx context.Context, _ callContext) (any, error) { return devices(svc.Scan(ctx)) }}, nil
	case "capabilities":
		return call{run: func(context.Context, callContext) (any, error) {
			return jsonapi.FromCapabilities(svc.Capabilities()), nil
		}}, nil
	case "inspect":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			d, err := svc.Inspect(ctx, p.Device)
			return jsonapi.FromDevice(d), err
		})
	case "pair", "unpair", "connect", "disconnect":
		change := map[string]func(*app.Service, context.Context, string) (app.Mutation, error){
			"pair": (*app.Service).Pair, "unpair": (*app.Service).Unpair, "connect": (*app.Service).Connect, "disconnect": (*app.Service).Disconnect,
		}[method]
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := change(svc, ctx, p.Device)
			return jsonapi.FromMutation(result), err
		})
	case "get":
		if p.All {
			return call{run: func(ctx context.Context, _ callContext) (any, error) {
				outcomes, err := svc.GetPropertyAll(ctx, p.Property)
				for i := range outcomes {
					if outcomes[i].Err != nil {
						outcomes[i].Err = domain.AsError(input.WithDeadlineHint(outcomes[i].Err, timeoutHint))
					}
				}
				return jsonapi.FromPropertyOutcomes(outcomes), err
			}}, need(p.Property)
		}
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := svc.GetProperty(ctx, p.Device, p.Property)
			return jsonapi.FromPropertyValue(result), err
		}, p.Property)
	case "set":
		value := jsonText(p.Value)
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := svc.SetProperty(ctx, p.Device, p.Property, value)
			return jsonapi.FromSetProperty(result), err
		}, p.Property, value)
	case "adapter":
		return call{run: func(ctx context.Context, _ callContext) (any, error) {
			adapters, err := svc.Adapters.List(ctx)
			return jsonapi.FromAdapters(adapters), err
		}}, nil
	case "adapter.set":
		value := jsonText(p.Value)
		if b, err := booleanValue(p.Value); err == nil {
			value = map[bool]string{true: "on", false: "off"}[b]
		}
		if err := need(p.Setting, value); err != nil {
			return call{}, err
		}
		change, err := input.AdapterChange(p.Setting, value)
		if err != nil {
			return call{}, err
		}
		return call{run: func(ctx context.Context, _ callContext) (any, error) {
			state, err := svc.Adapters.Set(ctx, change)
			return jsonapi.FromAdapter(state), err
		}}, nil
	case "subscribe":
		switch {
		case p.Devices:
			return call{stream: true, run: func(ctx context.Context, c callContext) (any, error) {
				return nil, svc.WatchDevices(ctx, c.interval, func(e app.DeviceEvent) error {
					c.emit(jsonapi.FromDeviceEvent(e))
					return nil
				})
			}}, nil
		case p.Device != "" && characteristic != "":
			return call{stream: true, device: p.Device, run: func(ctx context.Context, c callContext) (any, error) {
				return nil, svc.GATT.Watch(ctx, p.Device, characteristic, func(v app.GATTValue) error {
					c.emit(jsonapi.FromGATTNotification(v))
					return nil
				})
			}}, nil
		case p.Device != "" && p.Property != "":
			return call{stream: true, device: p.Device, run: func(ctx context.Context, c callContext) (any, error) {
				options := app.WatchOptions{Interval: c.interval, ReadTimeout: c.readTimeout, Exclusive: c.exclusive}
				return nil, svc.WatchProperty(ctx, p.Device, p.Property, options, func(e app.PropertyEvent) error {
					c.emit(jsonapi.FromPropertyEvent(e))
					return nil
				})
			}}, nil
		}
		return call{}, domain.NewError(domain.CodeUsage, "subscribe needs device and property, device and characteristic, or devices: true")
	case "gatt.services":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			services, err := svc.GATT.Services(ctx, p.Device)
			return jsonapi.FromGATTServices(services), err
		})
	case "gatt.characteristics":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			characteristics, err := svc.GATT.Characteristics(ctx, p.Device, p.Service)
			return jsonapi.FromGATTCharacteristics(characteristics), err
		})
	case "gatt.mtu":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := svc.GATT.MTU(ctx, p.Device)
			return jsonapi.FromGATTMTU(result), err
		})
	case "gatt.read":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := svc.GATT.Read(ctx, p.Device, characteristic)
			return jsonapi.FromGATTValue(result), err
		}, characteristic)
	case "gatt.descriptors":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			descriptors, err := svc.GATT.Descriptors(ctx, p.Device, characteristic)
			return jsonapi.FromGATTDescriptors(descriptors), err
		}, characteristic)
	case "gatt.read_descriptor":
		return device(func(ctx context.Context, _ callContext) (any, error) {
			result, err := svc.GATT.ReadDescriptor(ctx, p.Device, characteristic, p.Descriptor)
			return jsonapi.FromGATTValue(result), err
		}, characteristic, p.Descriptor)
	case "gatt.write", "gatt.write_descriptor":
		fields := []string{characteristic, p.Data}
		if method == "gatt.write_descriptor" {
			fields = []string{characteristic, p.Descriptor, p.Data}
		}
		if err := need(append([]string{p.Device}, fields...)...); err != nil {
			return call{}, err
		}
		value, err := input.Hex(p.Data)
		if err != nil {
			return call{}, err
		}
		return device(func(ctx context.Context, _ callContext) (any, error) {
			var result app.GATTWrite
			var err error
			if method == "gatt.write" {
				result, err = svc.GATT.Write(ctx, p.Device, characteristic, value, !p.WithoutResponse)
			} else {
				result, err = svc.GATT.WriteDescriptor(ctx, p.Device, characteristic, p.Descriptor, value)
			}
			return jsonapi.FromGATTWrite(result), err
		}, fields...)
	}
	return call{}, domain.NewError(domain.CodeUsage, "unknown method %q; see bt help serve", method)
}

func devices(list []domain.Device, err error) (any, error) {
	return jsonapi.FromDevices(list), err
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
