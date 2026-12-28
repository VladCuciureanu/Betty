package drivers

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// hostSession is the state one driver request may touch through host calls:
// the devices Betty supplied, and what the driver opened — channels, HID
// collections, GATT connections and subscriptions. Betty releases all of it
// when the request finishes.
type hostSession struct {
	devices map[string]protocol.Device
	// opened is what the driver holds, by namespace and ID, with how to
	// release it; order is the order it was opened in.
	opened map[resource]func(context.Context) error
	order  []resource
	// gatt holds one connection per device; subscriptions are read by ID.
	gatt          map[string]GATTConnection
	subscriptions map[string]*subscription
	next          int
}

// resource names something a driver opened. IDs are only unique within a
// namespace, since each host allocates its own.
type resource struct{ namespace, id string }

func newHostSession(devices []protocol.Device) *hostSession {
	s := &hostSession{devices: map[string]protocol.Device{}, opened: map[resource]func(context.Context) error{}, gatt: map[string]GATTConnection{}, subscriptions: map[string]*subscription{}}
	for _, device := range devices {
		s.devices[device.ID] = device
	}
	return s
}

func (s *hostSession) device(id string) (protocol.Device, error) {
	device, ok := s.devices[id]
	if !ok {
		return device, domain.NewError(domain.CodePermission, "driver cannot access device %q", id)
	}
	return device, nil
}

// open records that the driver holds id in namespace, released by release.
func (s *hostSession) open(namespace, id string, release func(context.Context) error) {
	key := resource{namespace, id}
	s.opened[key] = release
	s.order = append(s.order, key)
}

// owns reports whether the driver holds id in namespace.
func (s *hostSession) owns(namespace, id string) bool {
	_, ok := s.opened[resource{namespace, id}]
	return ok
}

// closed forgets id once the driver released it itself.
func (s *hostSession) closed(namespace, id string) { delete(s.opened, resource{namespace, id}) }

// closeSession releases everything the driver left open, newest first, so a
// subscription stops before its connection closes. Each release gets its
// own deadline, because the request's context may already be done, and
// none waits past it.
func (m *Manager) closeSession(s *hostSession) {
	for i := len(s.order) - 1; i >= 0; i-- {
		release, ok := s.opened[s.order[i]]
		if !ok {
			continue
		}
		bounded(func() {
			ctx, cancel := context.WithTimeout(context.Background(), channelCloseTimeout)
			defer cancel()
			_ = release(ctx)
		})
	}
}

// bounded runs f, a release that takes no context, but waits for it no
// longer than channelCloseTimeout, so a stuck Bluetooth stack can't hold up
// the end of a request.
func bounded(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(channelCloseTimeout):
	}
}

// subscription queues the values one GATT subscription receives until the
// driver asks for them.
type subscription struct {
	stop func()
	lost <-chan struct{}

	mu     sync.Mutex
	queue  [][]byte
	signal chan struct{}
}

const subscriptionQueue = 64

func (sub *subscription) push(value []byte) {
	sub.mu.Lock()
	if len(sub.queue) == subscriptionQueue {
		sub.queue = sub.queue[1:]
	}
	sub.queue = append(sub.queue, value)
	sub.mu.Unlock()
	select {
	case sub.signal <- struct{}{}:
	default:
	}
}

func (sub *subscription) pop() ([]byte, bool) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if len(sub.queue) == 0 {
		return nil, false
	}
	value := sub.queue[0]
	sub.queue = sub.queue[1:]
	return value, true
}

func (sub *subscription) wait(ctx context.Context) ([]byte, error) {
	for {
		if value, ok := sub.pop(); ok {
			return value, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-sub.lost:
			if value, ok := sub.pop(); ok {
				return value, nil
			}
			return nil, domain.NewError(domain.CodeDisconnected, "BLE device disconnected")
		case <-sub.signal:
		}
	}
}

// stream is a channel host: L2CAP or RFCOMM. Once open, a channel is read,
// written and closed by ID the same way on both.
type stream struct {
	name  string
	open  func(ctx context.Context, params json.RawMessage, s *hostSession) (string, error)
	read  func(context.Context, string, int) ([]byte, error)
	write func(context.Context, string, []byte) (int, error)
	close func(context.Context, string) error
}

func (m *Manager) l2capStream() stream {
	return stream{
		name: "L2CAP",
		open: func(ctx context.Context, params json.RawMessage, s *hostSession) (string, error) {
			var p protocol.L2CAPOpenParams
			if err := decode(params, &p); err != nil {
				return "", err
			}
			if _, err := s.device(p.DeviceID); err != nil {
				return "", err
			}
			return m.hosts.L2CAP.OpenL2CAP(ctx, p.DeviceID, p.PSM)
		},
		read: m.hosts.L2CAP.ReadL2CAP, write: m.hosts.L2CAP.WriteL2CAP, close: m.hosts.L2CAP.CloseL2CAP,
	}
}

func (m *Manager) rfcommStream() stream {
	return stream{
		name: "RFCOMM",
		open: func(ctx context.Context, params json.RawMessage, s *hostSession) (string, error) {
			var p protocol.RFCOMMOpenParams
			if err := decode(params, &p); err != nil {
				return "", err
			}
			if _, err := s.device(p.DeviceID); err != nil {
				return "", err
			}
			return m.hosts.RFCOMM.OpenRFCOMM(ctx, p.DeviceID, p.ServiceUUID)
		},
		read: m.hosts.RFCOMM.ReadRFCOMM, write: m.hosts.RFCOMM.WriteRFCOMM, close: m.hosts.RFCOMM.CloseRFCOMM,
	}
}

// hostCall is one host call a driver made.
type hostCall struct {
	driver    protocol.Manifest
	operation string // the method after its namespace, such as "open"
	params    json.RawMessage
	session   *hostSession
}

// namespace is one host-call namespace: the manifest permission it needs
// and its handler. Adding a channel kind means adding a row here.
type namespace struct {
	permission string
	handle     func(context.Context, hostCall) (any, error)
}

func (m *Manager) namespaces() map[string]namespace {
	return map[string]namespace{
		"l2cap":   {protocol.PermissionL2CAP, m.streamHandler("l2cap", m.l2capStream)},
		"rfcomm":  {protocol.PermissionRFCOMM, m.streamHandler("rfcomm", m.rfcommStream)},
		"storage": {protocol.PermissionStorage, m.handleStorage},
		"gatt":    {protocol.PermissionGATT, m.handleGATT},
		"hid":     {protocol.PermissionHID, m.handleHID},
	}
}

// hostPermissions maps each host-call namespace to the manifest permission
// it requires, for checks that don't make the call.
var hostPermissions = func() map[string]string {
	permissions := map[string]string{}
	for name, ns := range (&Manager{}).namespaces() {
		permissions[name] = ns.permission
	}
	return permissions
}()

func (m *Manager) handleHost(ctx context.Context, driver protocol.Manifest, message protocol.Message, s *hostSession) (json.RawMessage, error) {
	name, operation, _ := strings.Cut(message.Method, ".")
	ns, known := m.namespaces()[name]
	if !known {
		return nil, domain.NewError(domain.CodeUnsupported, "unsupported host method %q", message.Method)
	}
	if !hasPermission(driver, ns.permission) {
		return nil, domain.NewError(domain.CodePermission, "driver %s lacks %s permission", driver.ID, ns.permission)
	}
	result, err := ns.handle(ctx, hostCall{driver: driver, operation: operation, params: message.Params, session: s})
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func decode(params json.RawMessage, into any) error {
	if err := json.Unmarshal(params, into); err != nil {
		return domain.NewError(domain.CodeUsage, "invalid host call parameters: %v", err)
	}
	return nil
}

// readContext applies a host call's optional timeout_ms.
func readContext(ctx context.Context, timeoutMS int) (context.Context, context.CancelFunc, error) {
	if timeoutMS <= 0 {
		return ctx, func() {}, nil
	}
	if timeoutMS > 30000 {
		return nil, nil, domain.NewError(domain.CodeUsage, "timeout_ms must not exceed 30000")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	return ctx, cancel, nil
}

// streamHandler serves the host calls of the channel host stream returns,
// asked for when a call comes so that the table can be read without hosts.
func (m *Manager) streamHandler(name string, stream func() stream) func(context.Context, hostCall) (any, error) {
	return func(ctx context.Context, call hostCall) (any, error) {
		host, s := stream(), call.session
		if call.operation == "open" {
			channel, err := host.open(ctx, call.params, s)
			if err != nil {
				return nil, err
			}
			s.open(name, channel, func(ctx context.Context) error { return host.close(ctx, channel) })
			return map[string]string{"channel_id": channel}, nil
		}
		// Read, write and close take the same parameters on every stream.
		var p struct {
			ChannelID string `json:"channel_id"`
			MaxBytes  int    `json:"max_bytes"`
			TimeoutMS int    `json:"timeout_ms"`
			Data      string `json:"data"`
		}
		if err := decode(call.params, &p); err != nil {
			return nil, err
		}
		if !s.owns(name, p.ChannelID) {
			return nil, domain.NewError(domain.CodePermission, "driver does not own %s channel %q", host.name, p.ChannelID)
		}
		switch call.operation {
		case "read":
			if p.MaxBytes < 1 || p.MaxBytes > 65535 {
				return nil, domain.NewError(domain.CodeUsage, "max_bytes must be between 1 and 65535")
			}
			readCtx, cancel, err := readContext(ctx, p.TimeoutMS)
			if err != nil {
				return nil, err
			}
			defer cancel()
			data, err := host.read(readCtx, p.ChannelID, p.MaxBytes)
			if err != nil {
				return nil, err
			}
			return map[string]string{"data": hex.EncodeToString(data)}, nil
		case "write":
			data, err := hex.DecodeString(p.Data)
			if err != nil {
				return nil, domain.NewError(domain.CodeUsage, "invalid hexadecimal %s data", host.name)
			}
			written, err := host.write(ctx, p.ChannelID, data)
			if err != nil {
				return nil, err
			}
			return map[string]int{"written": written}, nil
		case "close":
			if err := host.close(ctx, p.ChannelID); err != nil {
				return nil, err
			}
			s.closed(name, p.ChannelID)
			return map[string]bool{"closed": true}, nil
		}
		return nil, domain.NewError(domain.CodeUnsupported, "unsupported host method %q", name+"."+call.operation)
	}
}

func (m *Manager) handleHID(ctx context.Context, call hostCall) (any, error) {
	operation, params, s := call.operation, call.params, call.session
	if operation == "open" {
		var p protocol.HIDOpenParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		device, err := s.device(p.DeviceID)
		if err != nil {
			return nil, err
		}
		address := ""
		for _, endpoint := range device.Endpoints {
			if endpoint.Address != "" {
				address = endpoint.Address
				break
			}
		}
		if address == "" {
			return nil, domain.NewError(domain.CodeUnsupported, "device %q has no Bluetooth address", p.DeviceID)
		}
		collection, err := m.hosts.HID.OpenHID(ctx, address, p.UsagePage, p.Usage)
		if err != nil {
			return nil, err
		}
		s.open("hid", collection.HandleID, func(ctx context.Context) error { return m.hosts.HID.CloseHID(ctx, collection.HandleID) })
		return collection, nil
	}
	var p struct {
		HandleID  string `json:"handle_id"`
		TimeoutMS int    `json:"timeout_ms"`
		ReportID  uint8  `json:"report_id"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !s.owns("hid", p.HandleID) {
		return nil, domain.NewError(domain.CodePermission, "driver does not own HID handle %q", p.HandleID)
	}
	switch operation {
	case "read":
		readCtx, cancel, err := readContext(ctx, p.TimeoutMS)
		if err != nil {
			return nil, err
		}
		defer cancel()
		data, err := m.hosts.HID.ReadHID(readCtx, p.HandleID)
		if err != nil {
			return nil, err
		}
		return map[string]string{"data": hex.EncodeToString(data)}, nil
	case "get_feature":
		data, err := m.hosts.HID.GetHIDFeature(ctx, p.HandleID, p.ReportID)
		if err != nil {
			return nil, err
		}
		return map[string]string{"data": hex.EncodeToString(data)}, nil
	case "close":
		if err := m.hosts.HID.CloseHID(ctx, p.HandleID); err != nil {
			return nil, err
		}
		s.closed("hid", p.HandleID)
		return map[string]bool{"closed": true}, nil
	}
	return nil, domain.NewError(domain.CodeUnsupported, "unsupported host method %q", "hid."+operation)
}

func (m *Manager) handleStorage(_ context.Context, call hostCall) (any, error) {
	driver, operation, params := call.driver, call.operation, call.params
	switch operation {
	case "get":
		var p protocol.StorageGetParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		value, found, err := m.storageGet(driver, p.Key)
		if err != nil {
			return nil, err
		}
		return map[string]any{"value": value, "found": found}, nil
	case "set":
		var p protocol.StorageSetParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := m.storageSet(driver, p.Key, p.Value); err != nil {
			return nil, err
		}
		return map[string]bool{"stored": true}, nil
	}
	return nil, domain.NewError(domain.CodeUnsupported, "unsupported host method %q", "storage."+operation)
}

// gattConnection returns the session's connection to a device, connecting
// through its BLE endpoint on first use.
func (m *Manager) gattConnection(ctx context.Context, s *hostSession, deviceID string) (GATTConnection, error) {
	if conn, ok := s.gatt[deviceID]; ok {
		return conn, nil
	}
	device, err := s.device(deviceID)
	if err != nil {
		return nil, err
	}
	address := ""
	for _, endpoint := range device.Endpoints {
		if endpoint.Transport == string(domain.TransportBLE) && endpoint.Address != "" {
			address = endpoint.Address
			break
		}
	}
	if address == "" {
		return nil, domain.NewError(domain.CodeUnsupported, "device %q has no BLE endpoint", deviceID)
	}
	conn, err := m.hosts.GATT.OpenGATT(ctx, address)
	if err != nil {
		return nil, err
	}
	s.gatt[deviceID] = conn
	s.open("gatt-connection", deviceID, func(context.Context) error { return conn.Close() })
	return conn, nil
}

func (m *Manager) handleGATT(ctx context.Context, call hostCall) (any, error) {
	operation, params, s := call.operation, call.params, call.session
	switch operation {
	case "services":
		var p protocol.GATTServicesParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		conn, err := m.gattConnection(ctx, s, p.DeviceID)
		if err != nil {
			return nil, err
		}
		services, err := conn.Services(ctx)
		if err != nil {
			return nil, err
		}
		return map[string][]protocol.GATTService{"services": services}, nil
	case "read", "subscribe":
		var p protocol.GATTCharacteristicParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		conn, err := m.gattConnection(ctx, s, p.DeviceID)
		if err != nil {
			return nil, err
		}
		if operation == "read" {
			data, err := conn.Read(ctx, p.ServiceUUID, p.CharacteristicUUID)
			if err != nil {
				return nil, err
			}
			return map[string]string{"data": hex.EncodeToString(data)}, nil
		}
		sub := &subscription{lost: conn.Lost(), signal: make(chan struct{}, 1)}
		stop, err := conn.Subscribe(ctx, p.ServiceUUID, p.CharacteristicUUID, sub.push)
		if err != nil {
			return nil, err
		}
		sub.stop = stop
		s.next++
		id := "gatt-" + strconv.Itoa(s.next)
		s.subscriptions[id] = sub
		s.open("gatt-subscription", id, func(context.Context) error { stop(); return nil })
		return map[string]string{"subscription_id": id}, nil
	case "write":
		var p protocol.GATTWriteParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		data, err := hex.DecodeString(p.Data)
		if err != nil {
			return nil, domain.NewError(domain.CodeUsage, "invalid hexadecimal GATT data")
		}
		conn, err := m.gattConnection(ctx, s, p.DeviceID)
		if err != nil {
			return nil, err
		}
		if err := conn.Write(ctx, p.ServiceUUID, p.CharacteristicUUID, data, p.WithoutResponse); err != nil {
			return nil, err
		}
		return map[string]bool{"written": true}, nil
	case "next":
		var p protocol.GATTNextParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		sub, ok := s.subscriptions[p.SubscriptionID]
		if !ok {
			return nil, domain.NewError(domain.CodePermission, "driver does not own subscription %q", p.SubscriptionID)
		}
		waitCtx, cancel, err := readContext(ctx, p.TimeoutMS)
		if err != nil {
			return nil, err
		}
		defer cancel()
		data, err := sub.wait(waitCtx)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, domain.NewError(domain.CodeTimeout, "no GATT value arrived within %d ms", p.TimeoutMS)
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"data": hex.EncodeToString(data)}, nil
	case "unsubscribe":
		var p protocol.GATTSubscriptionParams
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		sub, ok := s.subscriptions[p.SubscriptionID]
		if !ok {
			return nil, domain.NewError(domain.CodePermission, "driver does not own subscription %q", p.SubscriptionID)
		}
		sub.stop()
		delete(s.subscriptions, p.SubscriptionID)
		s.closed("gatt-subscription", p.SubscriptionID)
		return map[string]bool{"unsubscribed": true}, nil
	}
	return nil, domain.NewError(domain.CodeUnsupported, "unsupported host method %q", "gatt."+operation)
}
