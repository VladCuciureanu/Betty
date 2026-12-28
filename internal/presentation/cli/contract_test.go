package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/presentation/jsonapi"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

type fakeBackend struct {
	// mu guards known, which a test may change while a command runs.
	mu        sync.Mutex
	known     []domain.Device
	scanned   []domain.Device
	err       error
	scanErr   error
	scans     atomic.Int32
	mutations []string
	// mutationErr, when set, is what pair, unpair, connect, and disconnect
	// return.
	mutationErr error
}

func (b *fakeBackend) Capabilities() domain.Capabilities { return domain.Capabilities{} }
func (b *fakeBackend) Scan(context.Context) ([]domain.Device, error) {
	b.scans.Add(1)
	return b.scanned, b.scanErr
}
func (b *fakeBackend) List(context.Context) ([]domain.Device, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.known, b.err
}
func (b *fakeBackend) Pair(_ context.Context, d domain.Device) error {
	b.mutations = append(b.mutations, "pair "+d.ID)
	if b.mutationErr != nil {
		return b.mutationErr
	}
	return b.err
}
func (b *fakeBackend) Unpair(_ context.Context, d domain.Device) error {
	b.mutations = append(b.mutations, "unpair "+d.ID)
	if b.mutationErr != nil {
		return b.mutationErr
	}
	return b.err
}
func (b *fakeBackend) Connect(_ context.Context, d domain.Device) error {
	b.mutations = append(b.mutations, "connect "+d.ID)
	if b.mutationErr != nil {
		return b.mutationErr
	}
	return b.err
}
func (b *fakeBackend) Disconnect(_ context.Context, d domain.Device) error {
	b.mutations = append(b.mutations, "disconnect "+d.ID)
	if b.mutationErr != nil {
		return b.mutationErr
	}
	return b.err
}

type fakeBLE struct {
	// mu guards devices, battery, and err, which a test may change while a
	// command runs.
	mu      sync.Mutex
	devices []domain.Device
	battery []byte
	info    map[string]string
	err     error
	scanErr error
	reads   atomic.Int32
	// descriptorWrite is the last value written to a descriptor.
	descriptorWrite []byte
	// watchErr is what Watch returns, as when the link drops.
	watchErr error
}

func (b *fakeBLE) Scan(context.Context) ([]domain.Device, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.devices, b.scanErr
}
func (*fakeBLE) Services(context.Context, string) ([]domain.GATTService, error) {
	return nil, nil
}
func (*fakeBLE) Characteristics(context.Context, string, string) ([]domain.GATTCharacteristic, error) {
	return nil, nil
}
func (b *fakeBLE) Read(context.Context, string, string) ([]byte, error) {
	b.reads.Add(1)
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.battery, b.err
}
func (*fakeBLE) Write(context.Context, string, string, []byte, bool) error         { return nil }
func (b *fakeBLE) Watch(context.Context, string, string, func([]byte) error) error { return b.watchErr }
func (*fakeBLE) MTU(context.Context, string) (int, error)                          { return 247, nil }
func (*fakeBLE) Descriptors(context.Context, string, string) ([]domain.GATTDescriptor, error) {
	return []domain.GATTDescriptor{{CharacteristicUUID: "2a37", UUID: "00002902-0000-1000-8000-00805f9b34fb"}}, nil
}
func (b *fakeBLE) ReadDescriptor(context.Context, string, string, string) ([]byte, error) {
	return []byte{0x01, 0x00}, nil
}
func (b *fakeBLE) WriteDescriptor(_ context.Context, _, _, _ string, value []byte) error {
	b.descriptorWrite = value
	return nil
}

// ReadService serves info as the Device Information Service.
func (b *fakeBLE) ReadService(_ context.Context, _, service string) (map[string][]byte, error) {
	if service != domain.DeviceInformationService || b.err != nil {
		return nil, b.err
	}
	uuids := map[string]string{"manufacturer": "2a29", "model": "2a24", "firmware_version": "2a26"}
	out := map[string][]byte{}
	for field, value := range b.info {
		out[uuids[field]] = []byte(value)
	}
	return out, nil
}

type fakeHID struct{ readings []domain.BatteryReading }

func (h fakeHID) Batteries(context.Context) ([]domain.BatteryReading, error) {
	return h.readings, nil
}

// fakes connects bt to fake infrastructure.
func fakes(radio app.Radio, gatt app.GATT, batteries app.BatterySource) Connect {
	return func(Setup) (*app.Service, func(), error) {
		return newService(radio, gatt, batteries, nil), nil, nil
	}
}

func newService(radio app.Radio, gatt app.GATT, batteries app.BatterySource, drivers app.Drivers) *app.Service {
	ports := app.Ports{Radio: radio, GATT: gatt, Batteries: batteries, Drivers: drivers}
	if registry, ok := drivers.(app.DriverRegistry); ok {
		ports.Registry = registry
	}
	if adapters, ok := radio.(app.AdapterControl); ok {
		ports.Adapters = adapters
	}
	return app.New(ports)
}

// harness runs bt against fakes and captures both streams.
type harness struct {
	backend *fakeBackend
	ble     *fakeBLE
	hid     app.BatterySource
	stdout  bytes.Buffer
	stderr  bytes.Buffer
}

func newHarness() *harness {
	return &harness{backend: &fakeBackend{}, ble: &fakeBLE{}}
}

func (h *harness) run(args ...string) int {
	h.stdout.Reset()
	h.stderr.Reset()
	return Main(args, nil, &h.stdout, &h.stderr, "test", fakes(h.backend, h.ble, h.hid))
}

// data decodes the single JSON envelope on stdout into v.
func (h *harness) data(t *testing.T, v any) {
	t.Helper()
	var envelope struct {
		SchemaVersion int             `json:"schema_version"`
		Data          json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(h.stdout.Bytes(), &envelope); err != nil || envelope.SchemaVersion != 1 {
		t.Fatalf("stdout is not one JSON envelope: %v\n%s", err, h.stdout.String())
	}
	if err := json.Unmarshal(envelope.Data, v); err != nil {
		t.Fatalf("data: %v\n%s", err, envelope.Data)
	}
}

func (h *harness) errorCode(t *testing.T) domain.ErrorCode {
	t.Helper()
	var envelope struct {
		Error jsonapi.Error `json:"error"`
	}
	if err := json.Unmarshal(h.stderr.Bytes(), &envelope); err != nil {
		t.Fatalf("stderr is not a JSON error: %v\n%s", err, h.stderr.String())
	}
	return domain.ErrorCode(envelope.Error.Code)
}

func classicDevice(id, name, address string) domain.Device {
	return domain.Device{ID: id, Name: name, Paired: true, Endpoints: []domain.Endpoint{{ID: address, Address: address, Transport: domain.TransportOS}}}
}

func bleDevice(address, name string) domain.Device {
	return domain.Device{ID: "ble:" + address, Name: name, Endpoints: []domain.Endpoint{{ID: address, Address: address, Transport: domain.TransportBLE}}}
}

func TestGetUsesKnownDevicesWithoutScanning(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{bleDevice("AA:BB:CC:DD:EE:01", "Sensor")}
	h.ble.battery = []byte{89}
	if code := h.run("--json", "get", "Sensor", "battery"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var result jsonapi.PropertyResult
	h.data(t, &result)
	if result.Property != "battery" || string(result.Value) != `{"level":89}` || result.Unit != "%" {
		t.Fatalf("result=%+v", result)
	}
	if h.backend.scans.Load() != 0 {
		t.Fatal("get scanned although the device was already known")
	}
}

func TestGetScansWhenTheKnownDeviceLacksABLEEndpoint(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{classicDevice("os:1", "Headphones", "AA:BB:CC:DD:EE:02")}
	h.ble.devices = []domain.Device{bleDevice("aa-bb-cc-dd-ee-02", "")}
	h.ble.battery = []byte{70}
	if code := h.run("--json", "get", "Headphones", "battery"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var result jsonapi.PropertyResult
	h.data(t, &result)
	if result.DeviceID != "os:1" || string(result.Value) != `{"level":70}` {
		t.Fatalf("the BLE endpoint was not merged into the OS device: %+v", result)
	}
}

func TestDuplicateExactNamesAreAmbiguous(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{classicDevice("os:1", "Keyboard", "AA:BB:CC:DD:EE:03"), classicDevice("os:2", "Keyboard", "AA:BB:CC:DD:EE:04")}
	if code := h.run("connect", "Keyboard"); code != exitCode(domain.NewError(domain.CodeAmbiguous, "")) {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(h.stderr.String(), "os:1") || !strings.Contains(h.stderr.String(), "os:2") {
		t.Fatalf("human error does not list the candidates:\n%s", h.stderr.String())
	}
	if len(h.backend.mutations) != 0 {
		t.Fatalf("mutated an ambiguous device: %v", h.backend.mutations)
	}
}

func TestDeviceCanBeNamedByAddress(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{classicDevice("os:1", "Keyboard", "AA:BB:CC:DD:EE:03"), classicDevice("os:2", "Keyboard", "AA:BB:CC:DD:EE:04")}
	if code := h.run("--json", "connect", "aabbccddee04"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	if len(h.backend.mutations) != 1 || h.backend.mutations[0] != "connect os:2" {
		t.Fatalf("mutations=%v", h.backend.mutations)
	}
}

func TestMutationsReportVerifiedStateAndAreIdempotent(t *testing.T) {
	h := newHarness()
	device := classicDevice("os:1", "Speaker", "AA:BB:CC:DD:EE:05")
	h.backend.known = []domain.Device{device}
	if code := h.run("--json", "connect", "Speaker"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var result jsonapi.Mutation
	h.data(t, &result)
	if result != (jsonapi.Mutation{DeviceID: "os:1", Name: "Speaker", Action: "connect", Changed: true, Paired: true, Connected: true}) {
		t.Fatalf("result=%+v", result)
	}
	device.Connected = true
	h.backend.known = []domain.Device{device}
	h.backend.mutations = nil
	if code := h.run("--json", "connect", "Speaker"); code != 0 {
		t.Fatalf("code=%d", code)
	}
	h.data(t, &result)
	if result.Changed || len(h.backend.mutations) != 0 {
		t.Fatalf("connecting a connected device was not a no-op: %+v %v", result, h.backend.mutations)
	}
	if code := h.run("connect", "Speaker"); code != 0 || !strings.Contains(h.stdout.String(), "already connected") {
		t.Fatalf("human output=%q", h.stdout.String())
	}
	if code := h.run("--quiet", "connect", "Speaker"); code != 0 || h.stdout.Len() != 0 {
		t.Fatalf("--quiet printed %q", h.stdout.String())
	}
}

func TestPairScansForAnUnknownDevice(t *testing.T) {
	h := newHarness()
	h.backend.scanned = []domain.Device{{ID: "os:9", Name: "New Mouse", Endpoints: []domain.Endpoint{{Address: "AA:BB:CC:DD:EE:09", Transport: domain.TransportOS}}}}
	if code := h.run("--json", "pair", "New Mouse"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	if h.backend.scans.Load() != 1 || len(h.backend.mutations) != 1 || h.backend.mutations[0] != "pair os:9" {
		t.Fatalf("scans=%d mutations=%v", h.backend.scans.Load(), h.backend.mutations)
	}
}

func TestScanWarnsWhenOneSourceFails(t *testing.T) {
	h := newHarness()
	h.backend.scanned = []domain.Device{classicDevice("os:1", "Speaker", "AA:BB:CC:DD:EE:05")}
	h.ble.scanErr = domain.NewError(domain.CodePermission, "Bluetooth permission denied")
	if code := h.run("--json", "scan"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var devices []jsonapi.Device
	h.data(t, &devices)
	if len(devices) != 1 {
		t.Fatalf("devices=%+v", devices)
	}
	if !strings.Contains(h.stderr.String(), `"warning":{"message":"BLE scan failed: Bluetooth permission denied"}`) {
		t.Fatalf("stderr=%s", h.stderr.String())
	}
}

func TestEmptyResultsAreEmptyArrays(t *testing.T) {
	h := newHarness()
	if code := h.run("--json", "scan"); code != 0 || strings.TrimSpace(h.stdout.String()) != `{"schema_version":1,"data":[]}` {
		t.Fatalf("code=%d stdout=%s", code, h.stdout.String())
	}
}

func TestStandardDeviceInformationProperty(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{bleDevice("AA:BB:CC:DD:EE:01", "Sensor")}
	h.ble.info = map[string]string{"firmware_version": "1.2.3"}
	if code := h.run("--json", "get", "Sensor", "firmware_version"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var result jsonapi.PropertyResult
	h.data(t, &result)
	if string(result.Value) != `"1.2.3"` {
		t.Fatalf("result=%+v", result)
	}
}

func TestUnknownPropertyWithoutDriversNeedsADriver(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{bleDevice("AA:BB:CC:DD:EE:01", "Sensor")}
	if code := h.run("--json", "get", "Sensor", "noise_control"); code != exitCode(domain.NewError(domain.CodeDriverRequired, "")) {
		t.Fatalf("code=%d", code)
	}
	if h.errorCode(t) != domain.CodeDriverRequired {
		t.Fatalf("stderr=%s", h.stderr.String())
	}
}

func TestBackendErrorsKeepTheirCategory(t *testing.T) {
	h := newHarness()
	h.backend.err = domain.NewError(domain.CodePermission, "Bluetooth permission denied")
	if code := h.run("--json", "list"); code != exitCode(h.backend.err) || h.errorCode(t) != domain.CodePermission {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
}

func TestListIncludesCorrelatedHIDBattery(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{{ID: "macos:trackpad", Name: "Trackpad", Endpoints: []domain.Endpoint{{Address: "02-ab-cd-ef-01-01"}}}}
	h.hid = fakeHID{readings: []domain.BatteryReading{{Address: "02:AB:CD:EF:01:01", Battery: domain.SingleBattery(90)}}}
	if code := h.run("--json", "list"); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(h.stdout.String(), `"battery":{"value":{"level":90},"unit":"%","display":"90%","source":{"kind":"system"}}`) {
		t.Fatalf("stdout=%s", h.stdout.String())
	}
}

func TestWatchReportsChangesAndStopsOnCancel(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{bleDevice("AA:BB:CC:DD:EE:01", "Sensor")}
	h.ble.battery = []byte{50}
	var out bytes.Buffer
	c := &cli{service: newService(h.backend, h.ble, nil, nil), render: renderer{Out: &out, Err: &out, Mode: JSON}, opts: options{timeout: time.Second, interval: 5 * time.Millisecond}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.runCommand(app.WithReporter(ctx, c.render), "watch", "Sensor", "battery") }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"snapshot"`) {
		t.Fatalf("an unchanged value must be reported once:\n%s", out.String())
	}
	if h.backend.scans.Load() != 0 {
		t.Fatal("watch scanned")
	}
	if h.ble.reads.Load() < 2 {
		t.Fatal("watch did not poll")
	}
}

// syncBuffer is an output a test can read while a command writes to it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// waitFor waits until out contains want. Polling is slower on some CI
// machines, so the deadline is generous.
func waitFor(t *testing.T, out *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(out.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s:\n%s", want, out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// startWatch runs watch for battery on Sensor with a driver manager, which
// sees the device through the device list, until the test ends.
func startWatch(t *testing.T, h *harness, out *syncBuffer) {
	t.Helper()
	c := &cli{service: newService(h.backend, h.ble, nil, noDrivers{}), render: renderer{Out: out, Err: out, Mode: JSON}, opts: options{timeout: time.Second, interval: 5 * time.Millisecond}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.runCommand(app.WithReporter(ctx, c.render), "watch", "Sensor", "battery") }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("watch ended: %v\n%s", err, out.String())
		}
	})
}

func TestWatchSeesPropertiesTheOSUpdates(t *testing.T) {
	h := newHarness()
	sensor := func(level int) domain.Device {
		d := bleDevice("AA:BB:CC:DD:EE:01", "Sensor")
		d.Properties = map[string]domain.Property{"battery": {Value: domain.BatteryValue(domain.SingleBattery(level))}}
		return d
	}
	h.backend.known = []domain.Device{sensor(87)}
	var out syncBuffer
	startWatch(t, h, &out)
	waitFor(t, &out, `"event":"snapshot"`)
	h.backend.mu.Lock()
	h.backend.known = []domain.Device{sensor(42)}
	h.backend.mu.Unlock()
	waitFor(t, &out, `"level":42`)
}

func TestWatchReadsADeviceTheOSForgot(t *testing.T) {
	h := newHarness()
	d := bleDevice("AA:BB:CC:DD:EE:01", "Sensor")
	d.Properties = map[string]domain.Property{"battery": {Value: domain.BatteryValue(domain.SingleBattery(87))}}
	h.backend.known = []domain.Device{d}
	h.ble.battery = []byte{42}
	var out syncBuffer
	startWatch(t, h, &out)
	waitFor(t, &out, `"event":"snapshot"`)
	h.backend.mu.Lock()
	h.backend.known = nil
	h.backend.mu.Unlock()
	waitFor(t, &out, `"level":42`)
}

func TestWatchRetriesADeviceAScanMissed(t *testing.T) {
	h := newHarness()
	const address = "AA:BB:CC:DD:EE:01"
	h.backend.known = []domain.Device{classicDevice("os:1", "Sensor", address)}
	h.ble.devices = []domain.Device{bleDevice(address, "Sensor")}
	h.ble.battery = []byte{87}
	var out syncBuffer
	startWatch(t, h, &out)
	waitFor(t, &out, `"event":"snapshot"`)
	// The link drops, and the device is missing from the next scans.
	h.ble.mu.Lock()
	h.ble.devices, h.ble.err = nil, domain.NewError(domain.CodeDisconnected, "gone")
	h.ble.mu.Unlock()
	waitFor(t, &out, "no discoverable BLE endpoint")
	h.ble.mu.Lock()
	h.ble.devices, h.ble.err, h.ble.battery = []domain.Device{bleDevice(address, "Sensor")}, nil, []byte{42}
	h.ble.mu.Unlock()
	waitFor(t, &out, `"level":42`)
}

func TestClassifyContextError(t *testing.T) {
	interrupted, cancel := context.WithCancel(context.Background())
	if got := app.ClassifyContextError(context.DeadlineExceeded, interrupted, time.Second); domain.AsError(got).Code != domain.CodeTimeout {
		t.Fatalf("deadline: %v", got)
	}
	coded := domain.NewError(domain.CodeDisconnected, "gone")
	if got := app.ClassifyContextError(coded, interrupted, time.Second); !errors.Is(got, coded) {
		t.Fatalf("a coded error was replaced: %v", got)
	}
	cancel()
	if got := app.ClassifyContextError(errors.New("read failed"), interrupted, time.Second); domain.AsError(got).Code != domain.CodeCanceled || exitCode(got) != 130 {
		t.Fatalf("interrupt: %v", got)
	}
}

func TestGetAllReadsEveryKnownDevice(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{
		bleDevice("AA:BB:CC:DD:EE:01", "Sensor"),
		classicDevice("os:1", "Speaker", "AA:BB:CC:DD:EE:02"),
	}
	h.ble.battery = []byte{89}
	if code := h.run("--json", "get", "--all", "battery"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var entries []struct {
		DeviceID string          `json:"device_id"`
		Value    json.RawMessage `json:"value"`
		Error    *jsonapi.Error  `json:"error"`
	}
	h.data(t, &entries)
	if len(entries) != 2 {
		t.Fatalf("entries=%+v", entries)
	}
	for _, entry := range entries {
		switch entry.DeviceID {
		case "ble:AA:BB:CC:DD:EE:01":
			if !strings.Contains(string(entry.Value), "89") || entry.Error != nil {
				t.Errorf("sensor=%+v", entry)
			}
		default:
			// A Classic device without a driver has no battery to read.
			if entry.Value != nil || entry.Error == nil {
				t.Errorf("speaker=%+v", entry)
			}
		}
	}
	if h.backend.scans.Load() != 0 {
		t.Fatal("get --all scanned")
	}
}

func TestGetAllTakesOnePropertyAndNoDevice(t *testing.T) {
	h := newHarness()
	for _, args := range [][]string{{"get", "--all"}, {"get", "--all", "Sensor", "battery"}, {"get", "Sensor"}, {"list", "--all"}} {
		if code := h.run(args...); code != 2 {
			t.Errorf("bt %v: code=%d, want a usage error", args, code)
		}
	}
}

// adapterBackend adds adapter control to fakeBackend.
type adapterBackend struct {
	fakeBackend
	adapter domain.Adapter
	ignore  bool // pretend to apply changes without applying them
}

func (b *adapterBackend) Adapters(context.Context) ([]domain.Adapter, error) {
	return []domain.Adapter{b.adapter}, nil
}

func (b *adapterBackend) SetAdapter(_ context.Context, change domain.AdapterChange) (domain.Adapter, error) {
	if !b.ignore {
		if change.Powered != nil {
			b.adapter.Powered = change.Powered
		}
		if change.Name != nil {
			b.adapter.Name = *change.Name
		}
	}
	return b.adapter, nil
}

func TestAdapterReportsAndChangesTheAdapter(t *testing.T) {
	off := false
	backend := &adapterBackend{adapter: domain.Adapter{ID: "hci0", Name: "laptop", Powered: &off, Default: true}}
	h := newHarness()
	run := func(args ...string) int {
		h.stdout.Reset()
		h.stderr.Reset()
		return Main(args, nil, &h.stdout, &h.stderr, "test", fakes(backend, h.ble, nil))
	}
	if code := run("--json", "adapter"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var adapters []jsonapi.Adapter
	h.data(t, &adapters)
	if len(adapters) != 1 || adapters[0].ID != "hci0" || *adapters[0].Powered {
		t.Fatalf("adapters=%+v", adapters)
	}
	if code := run("--json", "adapter", "power", "on"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	var state jsonapi.Adapter
	h.data(t, &state)
	if state.Powered == nil || !*state.Powered {
		t.Fatalf("state=%+v", state)
	}
	backend.ignore = true
	if code := run("adapter", "power", "off"); code == 0 {
		t.Fatal("a change the adapter didn't make was reported as done")
	}
	for _, args := range [][]string{{"adapter", "power", "maybe"}, {"adapter", "volume", "up"}, {"adapter", "name", " "}, {"adapter", "power"}} {
		if code := run(args...); code != 2 {
			t.Errorf("bt %v: code=%d, want a usage error", args, code)
		}
	}
}

func TestGATTDescriptorCommands(t *testing.T) {
	h := newHarness()
	h.backend.known = []domain.Device{bleDevice("AA:BB:CC:DD:EE:01", "Sensor")}
	if code := h.run("--json", "gatt", "Sensor", "descriptors", "2a37"); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, h.stderr.String())
	}
	if code := h.run("--json", "gatt", "Sensor", "read-descriptor", "2a37", "2902"); code != 0 || !strings.Contains(h.stdout.String(), `"value":"0100"`) {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, h.stdout.String(), h.stderr.String())
	}
	if code := h.run("--json", "gatt", "Sensor", "write-descriptor", "2a37", "2902", "0200"); code != 0 || hex.EncodeToString(h.ble.descriptorWrite) != "0200" {
		t.Fatalf("code=%d written=%x stderr=%s", code, h.ble.descriptorWrite, h.stderr.String())
	}
	if code := h.run("gatt", "Sensor", "write-descriptor", "2a37", "2902", "zz"); code != 2 {
		t.Fatalf("a bad hex value: code=%d", code)
	}
}

// noDrivers is a driver manager with no drivers installed.
type noDrivers struct{}

func (noDrivers) Inspect(_ context.Context, devices []domain.Device, _ app.InspectPurpose) []domain.Device {
	return devices
}
func (noDrivers) GetProperty(_ context.Context, devices []domain.Device, _, _ string) ([]domain.Device, bool, error) {
	return devices, false, nil
}
func (noDrivers) SetProperty(_ context.Context, devices []domain.Device, _, _ string, _ domain.Value) ([]domain.Device, bool, error) {
	return devices, false, nil
}
func (noDrivers) Watch(context.Context, []domain.Device, string, string, func([]domain.Device) error) (bool, error) {
	return false, nil
}

// fakeRegistry is a driver registry whose upgrades succeed for installed
// drivers and report everything else as not installed.
type fakeRegistry struct {
	noDrivers
	installed string
}

func (fakeRegistry) List() ([]domain.Driver, error) { return nil, nil }
func (r fakeRegistry) Install(_ context.Context, source string) (domain.Driver, error) {
	return domain.Driver{Protocol: 1, ID: source, Name: source, Version: "1"}, nil
}
func (r fakeRegistry) Upgrade(_ context.Context, source string) (domain.Driver, error) {
	if source != r.installed {
		return domain.Driver{}, domain.NewError(domain.CodeNotFound, "driver %s is not installed", source)
	}
	return domain.Driver{Protocol: 1, ID: source, Name: source, Version: "2"}, nil
}
func (fakeRegistry) Remove(string) error              { return nil }
func (fakeRegistry) ExportState(string, string) error { return nil }
func (fakeRegistry) ImportState(string, string) error { return nil }
func (fakeRegistry) Check(context.Context, string) ([]domain.DriverCheck, error) {
	return nil, nil
}

// runCommand runs the command name with args, as Main does once it has
// connected.
func (c *cli) runCommand(ctx context.Context, name string, args ...string) error {
	command := findCommand(name)
	op, positional, err := command.resolve(args)
	if err != nil {
		return err
	}
	a, err := c.bind(command, op, positional)
	if err != nil {
		return err
	}
	return c.runOp(ctx, op, a)
}

func TestDriverUpgradeReportsTheNewVersionOrHowToInstall(t *testing.T) {
	var out bytes.Buffer
	c := &cli{service: newService(&fakeBackend{}, &fakeBLE{}, nil, fakeRegistry{installed: "acme/buds"}), render: renderer{Out: &out, Err: &out, Mode: JSON}, opts: options{timeout: time.Second}}
	if err := c.runCommand(context.Background(), "driver", "upgrade", "acme/buds"); err != nil || !strings.Contains(out.String(), `"version":"2"`) {
		t.Fatalf("err=%v out=%s", err, out.String())
	}
	err := c.runCommand(context.Background(), "driver", "upgrade", "acme/other")
	if e := domain.AsError(err); e == nil || e.Code != domain.CodeNotFound || !strings.HasSuffix(e.Message, "; use bt driver install") {
		t.Fatalf("err=%v", err)
	}
}

func TestDriverUpgradeReadsWellForPeople(t *testing.T) {
	var out bytes.Buffer
	c := &cli{service: newService(&fakeBackend{}, &fakeBLE{}, nil, fakeRegistry{installed: "acme/buds"}), render: renderer{Out: &out, Err: &out, Mode: Human}, opts: options{timeout: time.Second}}
	if err := c.runCommand(context.Background(), "driver", "upgrade", "acme/buds"); err != nil || !strings.HasPrefix(out.String(), "Upgraded driver acme/buds\nacme/buds 2  (acme/buds)\n") {
		t.Fatalf("err=%v out=%q", err, out.String())
	}
}
