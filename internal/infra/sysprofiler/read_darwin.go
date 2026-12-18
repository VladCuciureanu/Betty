//go:build darwin

package sysprofiler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
)

const (
	// toolPath is absolute so that nothing on PATH can stand in for it.
	toolPath = "/usr/sbin/system_profiler"
	// timeout bounds one run; a normal one takes about 0.15 s.
	timeout = 3 * time.Second
	// maxOutput caps what is read: a normal report is a few kilobytes.
	maxOutput = 4 << 20
	// maxAge is how long a report is reused, so one command runs the tool
	// once however many places ask, while a long-running `bt serve` or
	// `bt watch` still sees changes.
	maxAge = 2 * time.Second
)

var cache struct {
	sync.Mutex
	report Report
	at     time.Time
}

// Read runs system_profiler, or returns a report it made in the last
// maxAge. Concurrent callers wait for one run.
func Read(ctx context.Context) (Report, error) {
	cache.Lock()
	defer cache.Unlock()
	if !cache.at.IsZero() && time.Since(cache.at) < maxAge {
		return cache.report, nil
	}
	report, err := run(ctx)
	if err != nil {
		return Report{}, err
	}
	cache.report, cache.at = report, time.Now()
	return report, nil
}

func run(ctx context.Context) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Fixed arguments and no shell: nothing from the caller reaches the
	// command line.
	cmd := exec.CommandContext(ctx, toolPath, "SPBluetoothDataType", "-json")
	cmd.Env = []string{} // no inherited environment, such as a changed locale
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Report{}, err
	}
	if err := cmd.Start(); err != nil {
		return Report{}, err
	}
	var out bytes.Buffer
	_, copyErr := io.Copy(&out, io.LimitReader(stdout, maxOutput+1))
	// Drain anything past the cap so the tool isn't blocked writing.
	_, _ = io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		return Report{}, fmt.Errorf("system_profiler: %w", err)
	}
	if copyErr != nil {
		return Report{}, copyErr
	}
	if out.Len() > maxOutput {
		return Report{}, fmt.Errorf("system_profiler wrote more than %d bytes", maxOutput)
	}
	return Parse(out.Bytes())
}
