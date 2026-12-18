package app

import (
	"strings"
	"testing"
	"time"

	"github.com/vladcuciureanu/betty/internal/ble"
	"github.com/vladcuciureanu/betty/internal/domain"
	"github.com/vladcuciureanu/betty/internal/output"
)

func TestFlagsMayAppearAnywhere(t *testing.T) {
	o, args, err := parseArgs([]string{"get", "--json", "kb", "battery", "--timeout=3s", "--non-interactive"})
	if err != nil {
		t.Fatal(err)
	}
	if o.mode != output.JSON || !o.nonInteractive || o.timeout != 3*time.Second || !o.timeoutSet || strings.Join(args, " ") != "get kb battery" {
		t.Fatalf("o=%+v args=%v", o, args)
	}
}

func TestNegativeNumbersAndDoubleDashArePositional(t *testing.T) {
	_, args, err := parseArgs([]string{"set", "dev", "level", "-3", "--", "--json"})
	if err != nil || strings.Join(args, " ") != "set dev level -3 --json" {
		t.Fatalf("args=%v err=%v", args, err)
	}
}

func TestParseArgsRejectsBadFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--json", "--quiet", "scan"},
		{"--timeout", "0s", "scan"},
		{"--timeout", "-1s", "scan"},
		{"--timeout"},
		{"--frobnicate", "scan"},
		{"--json=yes", "scan"},
		{"--with-response", "--without-response", "gatt", "x", "write", "2a19", "01"},
	} {
		o, _, err := parseArgs(args)
		if domain.AsError(err).Code != domain.CodeUsage {
			t.Fatalf("%v: err=%v", args, err)
		}
		if args[0] == "--json" && o.mode != output.JSON {
			t.Fatalf("%v: a usage error after --json must render as JSON", args)
		}
	}
}

func TestHelpIsNeverAnError(t *testing.T) {
	for _, args := range [][]string{{}, {"help"}, {"-h"}, {"--help"}, {"--json", "--help"}, {"get", "-h"}, {"help", "gatt"}} {
		h := newHarness()
		if code := h.run(args...); code != 0 || h.stdout.Len() == 0 {
			t.Fatalf("bt %v: code=%d stdout=%q stderr=%q", args, code, h.stdout.String(), h.stderr.String())
		}
	}
	h := newHarness()
	h.run("help", "gatt")
	if !strings.Contains(h.stdout.String(), "--without-response") {
		t.Fatalf("gatt help lacks its subcommands:\n%s", h.stdout.String())
	}
}

func TestUnknownCommandIsAUsageErrorWithASuggestion(t *testing.T) {
	h := newHarness()
	connected := false
	code := run([]string{"lsit"}, &h.stdout, &h.stderr, "test", func(*application) { connected = true })
	if code != exitCode(domain.NewError(domain.CodeUsage, "")) || !strings.Contains(h.stderr.String(), `did you mean "list"`) {
		t.Fatalf("code=%d stderr=%q", code, h.stderr.String())
	}
	if connected {
		t.Fatal("an unknown command must not touch Bluetooth")
	}
}

func TestWrongArgumentCountShowsUsage(t *testing.T) {
	h := newHarness()
	if code := h.run("get", "kb"); code != 2 || !strings.Contains(h.stderr.String(), "usage: bt get <device> <property>") {
		t.Fatalf("code=%d stderr=%q", code, h.stderr.String())
	}
}

func TestCommandFlagsAreCheckedAgainstTheCommand(t *testing.T) {
	h := newHarness()
	if code := h.run("get", "kb", "battery", "--interval", "1s"); code != 2 {
		t.Fatalf("code=%d", code)
	}
}

func TestVersion(t *testing.T) {
	h := newHarness()
	if code := h.run("--version"); code != 0 || h.stdout.String() != "bt test\n" {
		t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
	}
	if code := h.run("--json", "version"); code != 0 || strings.TrimSpace(h.stdout.String()) != `{"schema_version":1,"data":{"version":"test"}}` {
		t.Fatalf("code=%d stdout=%q", code, h.stdout.String())
	}
}

func TestPairWaitsLongerForAPerson(t *testing.T) {
	pair := findCommand("pair")
	if got := (&application{opts: options{timeout: defaultTimeout}}).commandTimeout(pair); got != defaultPairTimeout {
		t.Fatalf("pair timeout=%s", got)
	}
	for _, o := range []options{{timeout: 5 * time.Second, timeoutSet: true}, {timeout: defaultTimeout, nonInteractive: true}} {
		if got := (&application{opts: o}).commandTimeout(pair); got != o.timeout {
			t.Fatalf("opts=%+v timeout=%s", o, got)
		}
	}
}

func TestAdapterFlag(t *testing.T) {
	opts, args, err := parseArgs([]string{"--adapter", "hci1", "list"})
	if err != nil || opts.adapter != "hci1" || len(args) != 1 {
		t.Fatalf("opts=%+v args=%v err=%v", opts, args, err)
	}
	if opts, _, err := parseArgs([]string{"--adapter=hci2", "scan"}); err != nil || opts.adapter != "hci2" {
		t.Fatalf("opts=%+v err=%v", opts, err)
	}
	if _, _, err := parseArgs([]string{"list", "--adapter"}); domain.AsError(err).Code != domain.CodeUsage {
		t.Fatalf("a missing adapter ID: %v", err)
	}
}

func TestSelectingAnAdapterNeedsAPlatformThatHasSeveral(t *testing.T) {
	// fakeBackend, like the macOS and Windows backends, can't select one.
	if err := selectAdapter(&fakeBackend{}, ble.New(), "hci1"); domain.AsError(err).Code != domain.CodeUnsupported {
		t.Fatalf("err=%v", err)
	}
}
