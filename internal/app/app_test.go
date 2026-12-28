package app_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/app"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// These tests drive the use cases that go through drivers against fakes of
// every port, so the driver paths are tested apart from any front end.

type radio struct {
	app.Radio // unused methods panic
	devices   []domain.Device
	scans     int
}

func (r *radio) List(context.Context) ([]domain.Device, error) {
	return slices.Clone(r.devices), nil
}
func (r *radio) Scan(context.Context) ([]domain.Device, error) {
	r.scans++
	return slices.Clone(r.devices), nil
}

type gatt struct {
	app.GATT // unused methods panic
	battery  []byte
	reads    int
}

func (g *gatt) Scan(context.Context) ([]domain.Device, error) { return nil, nil }
func (g *gatt) Read(_ context.Context, _, characteristic string) ([]byte, error) {
	g.reads++
	if characteristic != domain.BatteryLevelCharacteristic || g.battery == nil {
		return nil, domain.NewError(domain.CodeNotFound, "characteristic %s not found", characteristic)
	}
	return g.battery, nil
}

// drivers is one fake driver, which owns the device with ID owned.
type drivers struct {
	owned string
	// capabilities and properties are what the driver reports for owned.
	capabilities map[string]domain.DeviceCapability
	properties   map[string]domain.Property
	// getErr fails reads; decline makes the driver refuse every property.
	getErr  error
	decline bool
	// verified says whether a set reads the value back.
	verified bool
	// pushes are the values a watch reports, in order.
	pushes []domain.Value

	mu       sync.Mutex
	sets     []domain.Value
	gets     int
	purposes []app.InspectPurpose
	checks   []domain.DriverCheck
}

func (f *drivers) enrich(devices []domain.Device) []domain.Device {
	return domain.ApplyEnrichments(devices, map[string]domain.Enrichment{f.owned: {
		Identification: &domain.Identification{Vendor: "Acme", Model: "Buds"},
		Capabilities:   f.capabilities,
		Properties:     f.properties,
	}})
}

func (f *drivers) Inspect(_ context.Context, devices []domain.Device, purpose app.InspectPurpose) []domain.Device {
	f.mu.Lock()
	f.purposes = append(f.purposes, purpose)
	f.mu.Unlock()
	return f.enrich(devices)
}

func (f *drivers) GetProperty(_ context.Context, devices []domain.Device, deviceID, property string) ([]domain.Device, bool, error) {
	f.mu.Lock()
	f.gets++
	f.mu.Unlock()
	switch {
	case deviceID != f.owned:
		return devices, false, nil
	case f.decline:
		return devices, false, app.DriversDeclined{Err: domain.NewError(domain.CodeUnsupported, "the driver does not read %s", property)}
	case f.getErr != nil:
		return devices, false, f.getErr
	}
	return f.enrich(devices), true, nil
}

func (f *drivers) SetProperty(_ context.Context, devices []domain.Device, deviceID, property string, value domain.Value) ([]domain.Device, bool, error) {
	if deviceID != f.owned {
		return devices, false, nil
	}
	f.mu.Lock()
	f.sets = append(f.sets, value)
	f.mu.Unlock()
	f.properties = map[string]domain.Property{property: {Value: value, Verified: f.verified}}
	return f.enrich(devices), true, nil
}

func (f *drivers) Watch(_ context.Context, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (bool, error) {
	if deviceID != f.owned || len(f.pushes) == 0 {
		return false, nil
	}
	for _, value := range f.pushes {
		f.properties = map[string]domain.Property{property: {Value: value}}
		if err := onChange(f.enrich(slices.Clone(devices))); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (f *drivers) List() ([]domain.Driver, error) {
	return []domain.Driver{{ID: "acme/buds", Name: "Acme Buds"}}, nil
}
func (f *drivers) Install(context.Context, string) (domain.Driver, error) {
	return domain.Driver{}, nil
}
func (f *drivers) Upgrade(context.Context, string) (domain.Driver, error) {
	return domain.Driver{}, nil
}
func (f *drivers) Remove(string) error              { return nil }
func (f *drivers) ExportState(string, string) error { return nil }
func (f *drivers) ImportState(string, string) error { return nil }
func (f *drivers) Check(context.Context, string) ([]domain.DriverCheck, error) {
	return f.checks, nil
}

// reporter records warnings.
type reporter struct {
	mu       sync.Mutex
	warnings []string
}

func (r *reporter) Warn(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warnings = append(r.warnings, format)
}
func (*reporter) Debugf(string, ...any) {}

const budsID = "os:buds"

func buds() domain.Device {
	return domain.Device{ID: budsID, Name: "Buds", Paired: true, Connected: true, Endpoints: []domain.Endpoint{
		{ID: "AA:BB:CC:DD:EE:01", Address: "AA:BB:CC:DD:EE:01", Transport: domain.TransportOS},
		{ID: "AA:BB:CC:DD:EE:01", Address: "AA:BB:CC:DD:EE:01", Transport: domain.TransportBLE},
	}}
}

func noiseControl() domain.DeviceCapability {
	return domain.DeviceCapability{Status: domain.StatusAvailable, Kind: domain.KindEnum, Readable: true, Writable: true, Values: []string{"off", "anc"}}
}

type fixture struct {
	radio   *radio
	gatt    *gatt
	drivers *drivers
	report  *reporter
	service *app.Service
}

func newFixture(withDrivers bool) *fixture {
	f := &fixture{
		radio:  &radio{devices: []domain.Device{buds()}},
		gatt:   &gatt{},
		report: &reporter{},
		drivers: &drivers{owned: budsID, verified: true,
			capabilities: map[string]domain.DeviceCapability{"noise_control": noiseControl()},
			properties:   map[string]domain.Property{"noise_control": {Value: domain.TextValue("off")}},
		},
	}
	ports := app.Ports{Radio: f.radio, GATT: f.gatt}
	if withDrivers {
		ports.Drivers, ports.Registry = f.drivers, f.drivers
	}
	f.service = app.New(ports)
	return f
}

func (f *fixture) ctx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(app.WithReporter(context.Background(), f.report), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func code(err error) domain.ErrorCode { return domain.AsError(err).Code }

func TestListingAsksDriversAboutKnownDevicesOnly(t *testing.T) {
	f := newFixture(true)
	devices, err := f.service.List(f.ctx(t))
	if err != nil || len(devices) != 1 || devices[0].Identification == nil || devices[0].Identification.Model != "Buds" {
		t.Fatalf("devices=%+v err=%v", devices, err)
	}
	if !slices.Equal(f.drivers.purposes, []app.InspectPurpose{app.InspectList}) {
		t.Fatalf("purposes=%v", f.drivers.purposes)
	}
}

func TestADriverReadsItsOwnProperty(t *testing.T) {
	f := newFixture(true)
	result, err := f.service.GetProperty(f.ctx(t), "Buds", "noise_control")
	if err != nil || !result.Value.Equal(domain.TextValue("off")) || result.DeviceID != budsID {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestDriversThatDeclineLeaveBatteryToGATT(t *testing.T) {
	f := newFixture(true)
	f.drivers.decline = true
	f.gatt.battery = []byte{64}
	result, err := f.service.GetProperty(f.ctx(t), "Buds", "battery")
	if err != nil || !result.Value.Equal(domain.BatteryValue(domain.SingleBattery(64))) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestDriversThatDeclineAPropertyGiveTheirReason(t *testing.T) {
	f := newFixture(true)
	f.drivers.decline = true
	_, err := f.service.GetProperty(f.ctx(t), "Buds", "eq_preset")
	if code(err) != domain.CodeUnsupported || !strings.Contains(err.Error(), "does not read eq_preset") {
		t.Fatalf("err=%v", err)
	}
	if f.radio.scans != 0 {
		t.Fatal("a property the drivers declined was looked for with a scan")
	}
}

func TestAFailedDriverReadIsRetriedOnceAfterAScan(t *testing.T) {
	f := newFixture(true)
	f.drivers.getErr = domain.NewError(domain.CodeDisconnected, "the buds went away")
	_, err := f.service.GetProperty(f.ctx(t), "Buds", "noise_control")
	if code(err) != domain.CodeDisconnected || f.radio.scans != 1 || f.drivers.gets != 2 {
		t.Fatalf("err=%v scans=%d gets=%d", err, f.radio.scans, f.drivers.gets)
	}
}

func TestWithoutDriversOnlyStandardPropertiesCanBeRead(t *testing.T) {
	f := newFixture(false)
	if _, err := f.service.GetProperty(f.ctx(t), "Buds", "noise_control"); code(err) != domain.CodeDriverRequired {
		t.Fatalf("err=%v", err)
	}
	if _, err := f.service.SetProperty(f.ctx(t), "Buds", "noise_control", "anc"); code(err) != domain.CodeDriverRequired {
		t.Fatalf("err=%v", err)
	}
}

func TestSettingAPropertySendsTheDriverATypedValue(t *testing.T) {
	f := newFixture(true)
	volume := noiseControl()
	volume.Kind, volume.Values = domain.KindInteger, nil
	f.drivers.capabilities["volume"] = volume
	result, err := f.service.SetProperty(f.ctx(t), "Buds", "volume", "7")
	if err != nil || !result.Verified || !result.Value.Equal(domain.IntegerValue(7)) {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(f.drivers.sets) != 1 || !f.drivers.sets[0].Equal(domain.IntegerValue(7)) {
		t.Fatalf("sent %v", f.drivers.sets)
	}
	if len(f.report.warnings) != 0 {
		t.Fatalf("warnings=%v", f.report.warnings)
	}
}

func TestInvalidInputNeverReachesTheDriver(t *testing.T) {
	f := newFixture(true)
	if _, err := f.service.SetProperty(f.ctx(t), "Buds", "noise_control", "loud"); code(err) != domain.CodeUsage {
		t.Fatalf("err=%v", err)
	}
	if len(f.drivers.sets) != 0 {
		t.Fatalf("the driver got %v", f.drivers.sets)
	}
}

func TestAnUnverifiedSetIsReportedAsSuch(t *testing.T) {
	f := newFixture(true)
	f.drivers.verified = false
	if _, err := f.service.SetProperty(f.ctx(t), "Buds", "noise_control", "anc"); err != nil {
		t.Fatal(err)
	}
	if len(f.report.warnings) != 1 || !strings.Contains(f.report.warnings[0], "not as read back") {
		t.Fatalf("warnings=%v", f.report.warnings)
	}
}

func TestAReadOnlyPropertyCannotBeSet(t *testing.T) {
	f := newFixture(true)
	readOnly := noiseControl()
	readOnly.Writable = false
	f.drivers.capabilities["noise_control"] = readOnly
	if _, err := f.service.SetProperty(f.ctx(t), "Buds", "noise_control", "anc"); code(err) != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}

func TestADriverWatchReportsEachChangeOnce(t *testing.T) {
	f := newFixture(true)
	f.drivers.pushes = []domain.Value{domain.TextValue("off"), domain.TextValue("off"), domain.TextValue("anc")}
	var events []string
	err := f.service.WatchProperty(f.ctx(t), "Buds", "noise_control", app.WatchOptions{Interval: time.Millisecond, ReadTimeout: time.Second}, func(e app.PropertyEvent) error {
		text, _ := e.Value.Text()
		events = append(events, e.Event+":"+text)
		return nil
	})
	if err != nil || strings.Join(events, ",") != "snapshot:off,changed:anc" {
		t.Fatalf("events=%v err=%v", events, err)
	}
	if f.gatt.reads != 0 {
		t.Fatal("a watch a driver took was also polled")
	}
}

func TestDriverManagementNeedsTheRegistry(t *testing.T) {
	f := newFixture(false)
	if _, err := f.service.Drivers.List(); code(err) != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
	if err := f.service.Drivers.Remove("acme/buds"); code(err) != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}

func TestAFailedConformanceCheckFailsTheCommandButKeepsTheResults(t *testing.T) {
	f := newFixture(true)
	f.drivers.checks = []domain.DriverCheck{{Name: "prints a manifest", Passed: true}, {Name: "exits", Passed: false, Detail: "still running"}}
	results, err := f.service.Drivers.Check(f.ctx(t), "/bin/driver")
	if len(results) != 2 || code(err) != domain.CodeUnsupported || !strings.Contains(err.Error(), "1 of 2") {
		t.Fatalf("results=%v err=%v", results, err)
	}
	f.drivers.checks = f.drivers.checks[:1]
	if _, err := f.service.Drivers.Check(f.ctx(t), "/bin/driver"); err != nil {
		t.Fatal(err)
	}
}

type batteries []domain.BatteryReading

func (b batteries) Batteries(context.Context) ([]domain.BatteryReading, error) { return b, nil }

func TestAScanKeepsTheSystemsExactBatteryOverADriversEstimate(t *testing.T) {
	f := newFixture(true)
	exact := domain.Battery{Left: &domain.BatteryPart{Level: 100}, Right: &domain.BatteryPart{Level: 99}, Case: &domain.BatteryPart{Level: 28}}
	estimate := domain.Battery{Left: &domain.BatteryPart{Level: 100}, Right: &domain.BatteryPart{Level: 90}}.Property()
	estimate.Estimated, estimate.Resolution, estimate.Correlated, estimate.Source = true, 10, true, domain.DriverSource("acme/buds")
	f.drivers.properties = map[string]domain.Property{"battery": estimate}
	f.service = app.New(app.Ports{Radio: f.radio, GATT: f.gatt, Drivers: f.drivers, Registry: f.drivers,
		Batteries: batteries{{Address: "AA:BB:CC:DD:EE:01", Battery: exact}}})
	devices, err := f.service.Scan(f.ctx(t))
	if err != nil || len(devices) != 1 {
		t.Fatalf("devices=%+v err=%v", devices, err)
	}
	battery := devices[0].Properties["battery"]
	if !battery.Value.Equal(domain.BatteryValue(exact)) || battery.Source.Kind != domain.SourceSystem || battery.Estimated {
		t.Fatalf("battery=%+v", battery)
	}
}

// slowGATT never answers for the address slow, and reads 50% elsewhere.
type slowGATT struct {
	app.GATT
	slow string
}

func (g slowGATT) Read(ctx context.Context, address, _ string) ([]byte, error) {
	if address == g.slow {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return []byte{50}, nil
}

func TestGetAllKeepsWhatItReadWhenTheLastDeviceRunsOutOfTime(t *testing.T) {
	quick := buds()
	slow := domain.Device{ID: "ble:slow", Name: "Slow", Endpoints: []domain.Endpoint{{ID: "AA:BB:CC:DD:EE:09", Address: "AA:BB:CC:DD:EE:09", Transport: domain.TransportBLE}}}
	service := app.New(app.Ports{Radio: &radio{devices: []domain.Device{quick, slow}}, GATT: slowGATT{slow: "AA:BB:CC:DD:EE:09"}})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	outcomes, err := service.GetPropertyAll(ctx, "battery")
	if err != nil || len(outcomes) != 2 {
		t.Fatalf("outcomes=%+v err=%v", outcomes, err)
	}
	if outcomes[0].Err != nil || outcomes[1].Err == nil || outcomes[1].Err.Code != domain.CodeTimeout {
		t.Fatalf("outcomes=%+v, %+v", outcomes[0], outcomes[1].Err)
	}
}

// lateRadio lists no devices until its third List.
type lateRadio struct {
	radio
	mu    sync.Mutex
	lists int
}

func (r *lateRadio) List(ctx context.Context) ([]domain.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lists++; r.lists < 3 {
		return nil, nil
	}
	return r.radio.List(ctx)
}
func (r *lateRadio) Scan(ctx context.Context) ([]domain.Device, error) { return r.List(ctx) }

func TestAWatchWithDriversWaitsForADeviceThatIsNotThereYet(t *testing.T) {
	f := newFixture(true)
	f.gatt.battery = []byte{70}
	late := &lateRadio{radio: radio{devices: []domain.Device{buds()}}}
	service := app.New(app.Ports{Radio: late, GATT: f.gatt, Drivers: f.drivers, Registry: f.drivers})
	ctx, cancel := context.WithCancel(f.ctx(t))
	var got []app.PropertyEvent
	err := service.WatchProperty(ctx, "Buds", "battery", app.WatchOptions{Interval: time.Millisecond, ReadTimeout: time.Second}, func(e app.PropertyEvent) error {
		got = append(got, e)
		cancel()
		return nil
	})
	if err != nil || len(got) != 1 || !got[0].Value.Equal(domain.BatteryValue(domain.SingleBattery(70))) {
		t.Fatalf("events=%+v err=%v", got, err)
	}
}

func TestAPropertyNothingProvidesFailsWithoutAScan(t *testing.T) {
	f := newFixture(true)
	if _, err := f.service.GetProperty(f.ctx(t), "Buds", "typo"); code(err) != domain.CodeUnsupported {
		t.Fatalf("get: err=%v", err)
	}
	if _, err := f.service.SetProperty(f.ctx(t), "Buds", "typo", "on"); code(err) != domain.CodeUnsupported {
		t.Fatalf("set: err=%v", err)
	}
	if f.radio.scans != 0 {
		t.Fatalf("scanned %d times for a property the device's driver doesn't provide", f.radio.scans)
	}
}

// osOnlyRadio knows the device without its BLE endpoint until a scan, as
// BlueZ does for a device it remembers.
type osOnlyRadio struct{ radio }

func (r *osOnlyRadio) List(context.Context) ([]domain.Device, error) {
	d := buds()
	d.Endpoints = d.Endpoints[:1]
	return []domain.Device{d}, nil
}

// gattDrivers refuses a device without a BLE endpoint, as Betty's GATT host
// calls make a driver do.
type gattDrivers struct{ *drivers }

func (g gattDrivers) GetProperty(_ context.Context, devices []domain.Device, deviceID, property string) ([]domain.Device, bool, error) {
	if d, _ := domain.FindDevice(devices, deviceID); len(d.Endpoints) < 2 {
		return devices, false, app.DriversDeclined{Err: domain.NewError(domain.CodeUnsupported, "no BLE endpoint"), Refused: true}
	}
	return domain.ApplyEnrichments(devices, map[string]domain.Enrichment{deviceID: {Properties: map[string]domain.Property{property: {Value: domain.TextValue("on")}}}}), true, nil
}

func TestADriverThatNeedsGATTGetsAScanForTheBLEEndpoint(t *testing.T) {
	f := newFixture(true)
	r := &osOnlyRadio{radio{devices: []domain.Device{buds()}}}
	service := app.New(app.Ports{Radio: r, GATT: f.gatt, Drivers: gattDrivers{f.drivers}, Registry: f.drivers})
	got, err := service.GetProperty(f.ctx(t), "Buds", "mode")
	if err != nil || !got.Value.Equal(domain.TextValue("on")) || r.scans != 1 {
		t.Fatalf("got=%+v scans=%d err=%v", got, r.scans, err)
	}
}

func TestADriverErrorThatAScanCannotFixIsNotRetried(t *testing.T) {
	f := newFixture(true)
	f.drivers.getErr = domain.NewError(domain.CodePermission, "the driver may not do that")
	_, err := f.service.GetProperty(f.ctx(t), "Buds", "noise_control")
	if code(err) != domain.CodePermission || f.radio.scans != 0 || f.drivers.gets != 1 {
		t.Fatalf("err=%v scans=%d gets=%d", err, f.radio.scans, f.drivers.gets)
	}
}

func TestADeviceNoDriverClaimsIsScannedForItsAdvertisements(t *testing.T) {
	f := newFixture(true)
	f.drivers.owned = "someone-else"
	_, err := f.service.GetProperty(f.ctx(t), "Buds", "noise_control")
	if code(err) != domain.CodeUnsupported || f.radio.scans != 1 {
		t.Fatalf("err=%v scans=%d", err, f.radio.scans)
	}
}

func TestADeviceOnlyADriverNamesHasOneKey(t *testing.T) {
	f := newFixture(true)
	f.radio.devices[0].Name = "AA:BB:CC:DD:EE:01" // the OS knows it only by address
	key := f.service.DeviceKey(f.ctx(t), "Buds")
	if key != budsID {
		t.Fatalf("key=%q, want the device ID %q the driver's name resolves to", key, budsID)
	}
	if key := f.service.DeviceKey(f.ctx(t), "nothing"); key != "nothing" {
		t.Fatalf("unknown query key=%q", key)
	}
}

func TestWatchingDevicesReportsThemAsListDoes(t *testing.T) {
	f := newFixture(true)
	ctx, cancel := context.WithCancel(f.ctx(t))
	defer cancel()
	stop := errors.New("stop")
	var snapshot app.DeviceEvent
	err := f.service.WatchDevices(ctx, time.Millisecond, func(e app.DeviceEvent) error {
		snapshot = e
		return stop
	})
	if err != stop {
		t.Fatalf("err=%v, want emit's error to end the watch", err)
	}
	listed, _ := f.service.List(f.ctx(t))
	if snapshot.Event != "snapshot" || len(snapshot.Devices) != 1 || snapshot.Devices[0].Identification == nil || !reflect.DeepEqual(snapshot.Devices, listed) {
		t.Fatalf("snapshot=%+v\nlisted=%+v", snapshot, listed)
	}
}

// interruptedDrivers names the device until a cancel cuts them short.
type interruptedDrivers struct {
	*drivers
	cancel   func()
	inspects int
}

func (d *interruptedDrivers) Inspect(_ context.Context, devices []domain.Device, _ app.InspectPurpose) []domain.Device {
	if d.inspects++; d.inspects > 1 {
		d.cancel()
		return devices
	}
	return d.enrich(devices)
}

func TestCancellingADeviceWatchReportsNoChange(t *testing.T) {
	const address = "AA:BB:CC:DD:EE:01"
	r := &radio{devices: []domain.Device{{ID: "device", Name: address, Endpoints: []domain.Endpoint{{Address: address}}}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service := app.New(app.Ports{Radio: r, Drivers: &interruptedDrivers{drivers: &drivers{owned: "device"}, cancel: cancel}})
	var events []string
	err := service.WatchDevices(ctx, time.Millisecond, func(e app.DeviceEvent) error {
		events = append(events, e.Event)
		return nil
	})
	if err != nil || !reflect.DeepEqual(events, []string{"snapshot"}) {
		t.Fatalf("events=%v err=%v", events, err)
	}
}
