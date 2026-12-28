//go:build linux

package platform

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/infra/bluez"
)

const bluezService = "org.bluez"

type linuxBackend struct {
	conn    *dbus.Conn
	initErr error
	pairing PairingIO
	// selected is the adapter chosen with --adapter, such as "hci1", or
	// empty to choose one automatically.
	selected string
}

func (b *linuxBackend) SelectAdapter(id string) error {
	if strings.ContainsAny(id, "/ ") {
		return domain.NewError(domain.CodeUsage, "%q is not a BlueZ adapter ID such as hci1", id)
	}
	b.selected = id
	return nil
}

func newPlatformStack(pairing PairingIO) Stack {
	backend := newLinuxBackend(pairing)
	return Stack{Radio: backend, Adapters: backend, SelectAdapter: backend.SelectAdapter}
}

func newLinuxBackend(pairing PairingIO) *linuxBackend {
	// A private connection, not the shared dbus.SystemBus(): BlueZ tracks
	// discovery per D-Bus client, and the BLE library scans on the shared
	// connection at the same time. On one connection the second
	// StartDiscovery fails with "Operation already in progress".
	conn, err := dbus.ConnectSystemBus()
	return &linuxBackend{conn: conn, initErr: err, pairing: pairing}
}
func (b *linuxBackend) Capabilities() domain.Capabilities {
	return domain.Capabilities{Scan: domain.Supported, Pair: domain.Supported, Unpair: domain.Supported, Connect: domain.Supported, Disconnect: domain.Supported, GATT: domain.Supported}
}

func (b *linuxBackend) Scan(ctx context.Context) ([]domain.Device, error) {
	adapter, err := b.adapter(ctx)
	if err != nil {
		return nil, err
	}
	object := b.conn.Object(bluezService, adapter)
	call := object.CallWithContext(ctx, "org.bluez.Adapter1.StartDiscovery", 0)
	switch {
	case call.Err == nil:
		defer object.Call("org.bluez.Adapter1.StopDiscovery", 0)
	case ctx.Err() != nil || dbusName(call.Err) == "org.bluez.Error.InProgress":
		// StartDiscovery can stall while BlueZ serves another client's
		// discovery, such as the BLE scan running beside this one. BlueZ
		// shares one device tree between clients, so what that discovery
		// finds is listed below all the same.
	default:
		return nil, translateDBus(call.Err)
	}
	<-ctx.Done()
	listCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return b.List(listCtx)
}

func (b *linuxBackend) List(ctx context.Context) ([]domain.Device, error) {
	objects, err := b.objects(ctx)
	if err != nil {
		return nil, err
	}
	return b.devices(objects)
}

// devices reads every adapter's devices from BlueZ's objects, or only the
// devices of the adapter chosen with --adapter.
func (b *linuxBackend) devices(objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant) ([]domain.Device, error) {
	prefix := ""
	if b.selected != "" {
		adapter, err := b.chooseAdapter(objects)
		if err != nil {
			return nil, err
		}
		prefix = string(adapter) + "/"
	}
	var devices []domain.Device
	for path, interfaces := range objects {
		if !strings.HasPrefix(string(path), prefix) {
			continue
		}
		if d, ok := deviceFromObject(path, interfaces); ok {
			devices = append(devices, d)
		}
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	return devices, nil
}

// deviceFromObject reads a BlueZ device object. BlueZ adds a Battery1
// interface for devices that report battery: HID devices, LE devices with the
// Battery Service, and headsets through HFP.
func deviceFromObject(path dbus.ObjectPath, interfaces map[string]map[string]dbus.Variant) (domain.Device, bool) {
	props, ok := interfaces["org.bluez.Device1"]
	if !ok {
		return domain.Device{}, false
	}
	address, _ := variant[string](props, "Address")
	name, _ := variant[string](props, "Alias")
	if name == "" {
		name, _ = variant[string](props, "Name")
	}
	if name == "" {
		name = address
	}
	paired, _ := variant[bool](props, "Paired")
	connected, _ := variant[bool](props, "Connected")
	rssi, hasRSSI := variant[int16](props, "RSSI")
	uuids, _ := variant[[]string](props, "UUIDs")
	d := domain.Device{ID: "bluez:" + address, Name: name, Paired: paired, Connected: connected, Services: uuids, Endpoints: []domain.Endpoint{{ID: string(path), Address: address, Transport: domain.TransportOS}}}
	if hasRSSI {
		d.RSSI = &rssi
	}
	if percentage, ok := variant[byte](interfaces["org.bluez.Battery1"], "Percentage"); ok && percentage <= 100 {
		battery := domain.SingleBattery(int(percentage)).Property()
		battery.Source = domain.Source{Kind: domain.SourceSystem}
		d.Properties = map[string]domain.Property{"battery": battery}
		d.Capabilities = map[string]domain.DeviceCapability{"battery": domain.BatteryCapability()}
	}
	return d, true
}

func (b *linuxBackend) Pair(ctx context.Context, d domain.Device) error {
	path, err := endpointPath(d)
	if err != nil {
		return err
	}
	cleanup, agent, err := b.registerPairingAgent()
	if err != nil {
		return err
	}
	defer cleanup()
	device := b.conn.Object(bluezService, path)
	callErr := device.CallWithContext(ctx, "org.bluez.Device1.Pair", 0).Err
	if ctx.Err() != nil {
		// Cancelling the D-Bus call only stops waiting for the reply;
		// bluetoothd keeps pairing until told to stop.
		cancelCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = device.CallWithContext(cancelCtx, "org.bluez.Device1.CancelPairing", 0).Err
		return ctx.Err()
	}
	// AlreadyExists means the device is already paired, which is the goal.
	if callErr != nil && dbusName(callErr) != "org.bluez.Error.AlreadyExists" {
		if agent.needsInteraction() {
			return domain.NewError(domain.CodeInteraction, "pairing requires interactive input")
		}
		return translateDBus(callErr)
	}
	return b.waitProperty(ctx, path, "Paired", true, 0)
}
func (b *linuxBackend) Connect(ctx context.Context, d domain.Device) error {
	return b.deviceCall(ctx, d, "Connect", "Connected", true)
}
func (b *linuxBackend) Disconnect(ctx context.Context, d domain.Device) error {
	err := b.deviceCall(ctx, d, "Disconnect", "Connected", false)
	if errors.Is(err, errReverted) {
		return reverted(d.Name, "put it away, or stop its reconnecting from your desktop's Bluetooth settings")
	}
	return err
}
func (b *linuxBackend) Unpair(ctx context.Context, d domain.Device) error {
	path, err := endpointPath(d)
	if err != nil {
		return err
	}
	adapter := dbus.ObjectPath(strings.SplitN(string(path), "/dev_", 2)[0])
	call := b.conn.Object(bluezService, adapter).CallWithContext(ctx, "org.bluez.Adapter1.RemoveDevice", 0, path)
	if err := translateDBus(call.Err); err != nil {
		return err
	}
	return b.waitRemoved(ctx, path)
}
func (b *linuxBackend) deviceCall(ctx context.Context, d domain.Device, method, property string, desired bool) error {
	path, err := endpointPath(d)
	if err != nil {
		return err
	}
	if err := translateDBus(b.conn.Object(bluezService, path).CallWithContext(ctx, "org.bluez.Device1."+method, 0).Err); err != nil {
		return err
	}
	settle := time.Duration(0)
	if method == "Disconnect" {
		settle = disconnectSettle
	}
	return b.waitProperty(ctx, path, property, desired, settle)
}

func (b *linuxBackend) waitProperty(ctx context.Context, path dbus.ObjectPath, property string, desired bool, settle time.Duration) error {
	return waitForState(ctx, func() (bool, error) {
		var value dbus.Variant
		err := b.conn.Object(bluezService, path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, "org.bluez.Device1", property).Store(&value)
		if err != nil {
			return false, translateDBus(err)
		}
		current, _ := value.Value().(bool)
		return current, nil
	}, desired, settle, 100*time.Millisecond)
}

func (b *linuxBackend) waitRemoved(ctx context.Context, path dbus.ObjectPath) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		objects, err := b.objects(ctx)
		if err != nil {
			return err
		}
		if _, exists := objects[path]; !exists {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
func (b *linuxBackend) adapter(ctx context.Context) (dbus.ObjectPath, error) {
	objects, err := b.objects(ctx)
	if err != nil {
		return "", err
	}
	return b.chooseAdapter(objects)
}

// chooseAdapter returns the adapter selected with --adapter, or else one
// chosen automatically, among BlueZ's objects.
func (b *linuxBackend) chooseAdapter(objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant) (dbus.ObjectPath, error) {
	// Prefer a powered adapter, then the lowest path (hci0 before hci1), so
	// the choice does not depend on map iteration order.
	var adapters []dbus.ObjectPath
	for path, i := range objects {
		if _, ok := i["org.bluez.Adapter1"]; ok {
			adapters = append(adapters, path)
		}
	}
	slices.Sort(adapters)
	if b.selected != "" {
		for _, path := range adapters {
			if strings.HasSuffix(string(path), "/"+b.selected) {
				return path, nil
			}
		}
		return "", domain.NewError(domain.CodeNotFound, "no BlueZ adapter %q", b.selected)
	}
	for _, path := range adapters {
		if powered, _ := variant[bool](objects[path]["org.bluez.Adapter1"], "Powered"); powered {
			return path, nil
		}
	}
	if len(adapters) > 0 {
		return adapters[0], nil
	}
	return "", domain.NewError(domain.CodeUnavailable, "no BlueZ Bluetooth adapter found")
}
func (b *linuxBackend) objects(ctx context.Context) (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, error) {
	if err := b.busError(); err != nil {
		return nil, err
	}
	var out map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := b.conn.Object(bluezService, "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&out)
	return out, translateDBus(err)
}
func variant[T any](props map[string]dbus.Variant, key string) (T, bool) {
	var zero T
	value, ok := props[key]
	if !ok {
		return zero, false
	}
	typed, ok := value.Value().(T)
	return typed, ok
}
func endpointPath(d domain.Device) (dbus.ObjectPath, error) {
	for _, e := range d.Endpoints {
		if strings.HasPrefix(e.ID, "/org/bluez/") {
			return dbus.ObjectPath(e.ID), nil
		}
	}
	return "", domain.NewError(domain.CodeUnsupported, "device has no BlueZ endpoint")
}
func translateDBus(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if name := dbusName(err); name != "" {
		if code, ok := bluez.Code(name); ok {
			return domain.NewError(code, "BlueZ: %v (%s)", err, name)
		}
	}
	// An error BlueZ doesn't name, or a bus failure: Bluetooth itself is
	// unavailable, as macOS and Windows report their unknown failures.
	e := domain.NewError(domain.CodeUnavailable, "BlueZ: %v", err)
	e.Cause = err
	return e
}

// dbusName returns the D-Bus error name of err, or "". godbus returns both
// dbus.Error values and *dbus.Error pointers depending on the call path.
func dbusName(err error) string {
	var value dbus.Error
	if errors.As(err, &value) {
		return value.Name
	}
	var pointer *dbus.Error
	if errors.As(err, &pointer) && pointer != nil {
		return pointer.Name
	}
	return ""
}

// busError reports a system D-Bus that could not be reached when the backend
// started, or nil.
func (b *linuxBackend) busError() error {
	if b.initErr == nil {
		return nil
	}
	return domain.NewError(domain.CodeUnavailable, "cannot connect to system D-Bus: %v", b.initErr)
}
