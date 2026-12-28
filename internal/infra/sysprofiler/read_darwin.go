//go:build darwin

package sysprofiler

import (
	"context"
	"fmt"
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
	err    error
	at     time.Time
}

// Read runs system_profiler, or returns a report it made in the last
// maxAge. Concurrent callers wait for one run. A failure is kept as long, so
// a tool that hangs or is missing doesn't slow every caller down.
func Read(ctx context.Context) (Report, error) {
	cache.Lock()
	defer cache.Unlock()
	if !cache.at.IsZero() && time.Since(cache.at) < maxAge {
		return cache.report, cache.err
	}
	report, err := run(ctx)
	if err != nil && ctx.Err() != nil {
		// The caller ran out of time, which says nothing about the tool.
		return Report{}, err
	}
	cache.report, cache.err, cache.at = report, err, time.Now()
	return report, err
}

func run(ctx context.Context) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Fixed arguments and no shell: nothing from the caller reaches the
	// command line.
	cmd := exec.CommandContext(ctx, toolPath, "SPBluetoothDataType", "-json")
	cmd.Env = []string{} // no inherited environment, such as a changed locale
	// A child of the tool could hold its output open after the timeout killed
	// it, so stop waiting for the output soon after.
	cmd.WaitDelay = 200 * time.Millisecond
	var out cappedBuffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return Report{}, fmt.Errorf("system_profiler: %w", err)
	}
	if len(out.data) > maxOutput {
		return Report{}, fmt.Errorf("system_profiler wrote more than %d bytes", maxOutput)
	}
	return Parse(out.data)
}

// cappedBuffer keeps just over maxOutput bytes and drops the rest, so the
// tool is never blocked writing.
type cappedBuffer struct{ data []byte }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := maxOutput + 1 - len(b.data); room > 0 {
		b.data = append(b.data, p[:min(room, len(p))]...)
	}
	return len(p), nil
}
