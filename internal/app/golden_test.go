package app

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/hidbattery"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// goldenBackend knows a device with every field set, so the golden files pin
// the whole output contract.
func goldenBackend() *adapterBackend {
	rssi, vendor, product := int16(-52), uint16(0x004c), uint16(0x2024)
	seen := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	minimum, maximum, step := 0.0, 10.0, 1.0
	on, off := true, false
	full := domain.Device{
		ID: "os:full", Name: "Full Headphones", Paired: true, Connected: true, RSSI: &rssi,
		VendorID: &vendor, ProductID: &product,
		Services:         []string{"110b", "180f"},
		Information:      map[string]string{"manufacturer": "Acme"},
		ManufacturerData: []domain.ManufacturerData{{CompanyID: 0x004c, Data: "0719"}},
		ServiceData:      []domain.ServiceData{{UUID: "fe2c", Data: "00"}},
		Identification:   &domain.Identification{Vendor: "Acme", Family: "Headphones", Model: "One", Confidence: "model"},
		PossibleMatches:  []string{"os:other"},
		Properties: map[string]domain.Property{
			"battery": {Value: json.RawMessage(`{"left":{"level":80},"right":{"level":70}}`), Unit: "%", Display: "L 80% R 70%", Estimated: true, Resolution: 10, Correlated: true},
			"mode":    {Value: json.RawMessage(`"anc"`), Verified: true},
		},
		Capabilities: map[string]domain.DeviceCapability{
			"battery": {Status: domain.StatusAvailable, Kind: domain.KindBattery, Readable: true},
			"mode":    {Status: domain.StatusAvailable, Kind: domain.KindEnum, Readable: true, Writable: true, Values: []string{"anc", "off"}, RequiresConnection: true},
			"level":   {Status: domain.StatusAvailable, Kind: domain.KindInteger, Readable: true, Writable: true, Minimum: &minimum, Maximum: &maximum, Step: &step},
			"eq":      {Status: domain.StatusPlanned, Kind: domain.KindString, Reason: "not yet decoded"},
		},
		Endpoints: []domain.Endpoint{
			{ID: "AA:BB:CC:DD:EE:01", Transport: domain.TransportOS, Address: "AA:BB:CC:DD:EE:01"},
			{ID: "AA:BB:CC:DD:EE:01", Transport: domain.TransportBLE, Address: "AA:BB:CC:DD:EE:01"},
		},
		LastSeenAt: &seen,
	}
	sensor := bleDevice("AA:BB:CC:DD:EE:02", "Sensor")
	twinA := classicDevice("os:twin-a", "Twin", "AA:BB:CC:DD:EE:03")
	twinB := classicDevice("os:twin-b", "Twin", "AA:BB:CC:DD:EE:04")
	plain := classicDevice("os:plain", "Plain Speaker", "AA:BB:CC:DD:EE:05")
	plain.Paired = false
	b := &adapterBackend{adapter: domain.Adapter{ID: "hci0", Name: "laptop", Address: "00:11:22:33:44:55", Powered: &on, Discoverable: &off, Pairable: &on, Default: true}}
	b.known = []domain.Device{full, sensor, twinA, twinB, plain}
	b.scanned = []domain.Device{bleDevice("AA:BB:CC:DD:EE:06", "Beacon")}
	return b
}

func goldenHarness() (*harness, *adapterBackend) {
	h := newHarness()
	h.ble.battery = []byte{64}
	h.ble.info = map[string]string{"manufacturer": "Acme", "model": "S1"}
	h.ble.devices = []domain.Device{bleDevice("AA:BB:CC:DD:EE:07", "Tag")}
	h.hid = fakeHID{observations: []hidbattery.Observation{{Address: "AA:BB:CC:DD:EE:05", Percentage: 55, Source: "hid"}}}
	return h, goldenBackend()
}

var goldenCommands = [][]string{
	{"version"},
	{"list"},
	{"scan"},
	{"inspect", "Full Headphones"},
	{"inspect", "Sensor"},
	{"inspect", "Twin"},
	{"inspect", "nothing"},
	{"get", "Full Headphones", "battery"},
	{"get", "Full Headphones", "mode"},
	{"get", "Sensor", "battery"},
	{"get", "Sensor", "model"},
	{"get", "Plain Speaker", "battery"},
	{"get", "--all", "battery"},
	{"get", "Sensor", "volume"},
	{"set", "Full Headphones", "mode", "loud"},
	{"set", "Sensor", "mode", "anc"},
	{"pair", "Plain Speaker"},
	{"pair", "Sensor"},
	{"connect", "Full Headphones"},
	{"connect", "Twin"},
	{"disconnect", "Full Headphones"},
	{"unpair", "Plain Speaker"},
	{"capabilities"},
	{"adapter"},
	{"adapter", "name", "desk"},
	{"adapter", "power", "maybe"},
	{"gatt", "Sensor", "services"},
	{"gatt", "Sensor", "characteristics"},
	{"gatt", "Sensor", "read", "2a19"},
	{"gatt", "Sensor", "write", "2a19", "0x0102", "--without-response"},
	{"gatt", "Sensor", "write", "2a19", "0102"},
	{"gatt", "Sensor", "mtu"},
	{"gatt", "Sensor", "descriptors", "2a37"},
	{"gatt", "Sensor", "read-descriptor", "2a37", "2902"},
	{"gatt", "Sensor", "write-descriptor", "2a37", "2902", "0100"},
	{"gatt", "Plain Speaker", "mtu"},
	{"gatt", "Sensor", "fly"},
	{"driver", "list"},
	{"lsit"},
	{"get", "--interval", "1s", "Sensor", "battery"},
}

// TestOutputMatchesTheGoldenFiles pins the exact JSON and human output of
// every command, so refactoring cannot change Betty's output contract.
// Run with -update to rewrite the files after an intended change.
func TestOutputMatchesTheGoldenFiles(t *testing.T) {
	var got strings.Builder
	for _, mode := range []string{"--json", ""} {
		for _, command := range goldenCommands {
			h, platform := goldenHarness()
			args := append([]string{}, command...)
			if mode != "" {
				args = append([]string{mode}, args...)
			}
			h.stdout.Reset()
			h.stderr.Reset()
			code := run(args, &h.stdout, &h.stderr, "test", func(a *application) { a.backend, a.ble, a.hid = platform, h.ble, h.hid })
			fmt.Fprintf(&got, "$ bt %s\nexit %d\n--- stdout\n%s--- stderr\n%s\n", strings.Join(args, " "), code, h.stdout.String(), h.stderr.String())
		}
	}
	compareGolden(t, "cli.golden", got.String())
}

// TestServeMatchesTheGoldenFile pins bt serve's responses.
func TestServeMatchesTheGoldenFile(t *testing.T) {
	h, platform := goldenHarness()
	requests := []string{
		`{"schema_version":1,"type":"request","id":"1","method":"list"}`,
		`{"schema_version":1,"type":"request","id":"2","method":"inspect","params":{"device":"Full Headphones"}}`,
		`{"schema_version":1,"type":"request","id":"3","method":"get","params":{"device":"Sensor","property":"battery"}}`,
		`{"schema_version":1,"type":"request","id":"4","method":"get","params":{"all":true,"property":"battery"}}`,
		`{"schema_version":1,"type":"request","id":"5","method":"set","params":{"device":"Full Headphones","property":"level","value":2.5}}`,
		`{"schema_version":1,"type":"request","id":"6","method":"connect","params":{"device":"Twin"}}`,
		`{"schema_version":1,"type":"request","id":"7","method":"disconnect","params":{"device":"Full Headphones"}}`,
		`{"schema_version":1,"type":"request","id":"8","method":"capabilities"}`,
		`{"schema_version":1,"type":"request","id":"9","method":"adapter"}`,
		`{"schema_version":1,"type":"request","id":"10","method":"adapter.set","params":{"setting":"discoverable","value":true}}`,
		`{"schema_version":1,"type":"request","id":"11","method":"gatt.read","params":{"device":"Sensor","service":"180f","characteristic":"2a19"}}`,
		`{"schema_version":1,"type":"request","id":"12","method":"gatt.write","params":{"device":"Sensor","characteristic":"2a19","data":"01","without_response":true}}`,
		`{"schema_version":1,"type":"request","id":"13","method":"gatt.mtu","params":{"device":"Sensor"}}`,
		`{"schema_version":1,"type":"request","id":"14","method":"gatt.descriptors","params":{"device":"Sensor","characteristic":"2a37"}}`,
		`{"schema_version":1,"type":"request","id":"15","method":"gatt.read_descriptor","params":{"device":"Sensor","characteristic":"2a37","descriptor":"2902"}}`,
		`{"schema_version":1,"type":"request","id":"16","method":"get","params":{"device":"Sensor"}}`,
		`{"schema_version":1,"type":"request","id":"17","method":"fly"}`,
		`{"schema_version":1,"type":"request","id":"18","method":"cancel","params":{"request":"99"}}`,
		`{"schema_version":1,"type":"request","id":"19","method":"subscribe","params":{"devices":true}}`,
		`{"schema_version":1,"type":"request","id":"20","method":"cancel","params":{"request":"19"}}`,
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan struct{})
	go func() {
		run([]string{"serve"}, outW, io.Discard, "test", func(a *application) {
			a.backend, a.ble, a.hid, a.stdin = platform, h.ble, h.hid, inR
		})
		outW.Close()
		close(done)
	}()
	replies := bufio.NewScanner(outR)
	replies.Buffer(nil, 1<<20)
	var got strings.Builder
	for i, request := range requests {
		fmt.Fprintf(&got, "> %s\n", request)
		if _, err := io.WriteString(inW, request+"\n"); err != nil {
			t.Fatal(err)
		}
		// Read until the request's response, keeping the events before it.
		var id struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(request), &id)
		if i == len(requests)-1 {
			break // its reply and the subscription's race; read below
		}
		for replies.Scan() {
			line := replies.Text()
			fmt.Fprintf(&got, "< %s\n", line)
			var reply struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			}
			_ = json.Unmarshal([]byte(line), &reply)
			if reply.ID == id.ID || (reply.Type == "response" && reply.ID == "") {
				break
			}
		}
	}
	inW.Close()
	// The cancel's response and the subscription's arrive in either order.
	var last []string
	for replies.Scan() {
		last = append(last, replies.Text())
	}
	slices.Sort(last)
	for _, line := range last {
		fmt.Fprintf(&got, "< %s\n", line)
	}
	<-done
	compareGolden(t, "serve.golden", got.String())
}

func compareGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; run go test -run Golden -update", err)
	}
	if string(want) != got {
		t.Errorf("output differs from %s; run with -update if the change is intended\n%s", path, diffLines(string(want), got))
	}
}

// diffLines shows the first lines that differ.
func diffLines(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out strings.Builder
	shown := 0
	for i := 0; i < max(len(w), len(g)) && shown < 10; i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			fmt.Fprintf(&out, "line %d\n  want: %s\n  got:  %s\n", i+1, a, b)
			shown++
		}
	}
	return out.String()
}
