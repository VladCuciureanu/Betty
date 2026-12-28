package drivers

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// pool runs driver processes. Without reuse each request gets its own;
// with reuse one process per driver serves every request of the command
// until Close.
type pool struct {
	// Zero values select the defaults in process.go; tests shorten them.
	inspectTimeout time.Duration
	exitGrace      time.Duration
	// OnDriverLog, when set, receives each line a driver writes to stderr,
	// up to 64 KiB per driver process. Otherwise stderr is discarded.
	OnDriverLog func(driverID, line string)
	// reuse keeps driver processes in procs until Close; see SetReuse.
	reuse  bool
	mu     sync.Mutex
	procs  map[string]*driverProcess
	closed bool
}

func (p *pool) inspectBudget() time.Duration {
	if p.inspectTimeout > 0 {
		return p.inspectTimeout
	}
	return defaultInspectTimeout
}

func (p *pool) exitBudget() time.Duration {
	if p.exitGrace > 0 {
		return p.exitGrace
	}
	return defaultExitGrace
}

// driverProcess is a running driver. Without reuse it serves one request;
// with reuse it serves every request of the command until Close.
type driverProcess struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	encoder *json.Encoder
	reader  *bufio.Reader
	log     *lineLog
	exited  chan error // receives Wait's result once
}

// start runs the driver executable at path.
func (pl *pool) start(id, path string) (*driverProcess, error) {
	// Not CommandContext: a reused process outlives each request's context.
	// exchange kills it when a request's context ends.
	cmd := exec.Command(path)
	// Without a log, stderr is left nil (the null device) rather than
	// io.Discard, so no copy goroutine runs at all. With one, WaitDelay stops
	// a pipe inherited by a grandchild from keeping Wait blocked.
	cmd.WaitDelay = pl.exitBudget()
	p := &driverProcess{cmd: cmd, exited: make(chan error, 1)}
	if pl.OnDriverLog != nil {
		p.log = newLineLog(func(line string) { pl.OnDriverLog(id, line) })
		cmd.Stderr = p.log
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// Not StdoutPipe: Wait closes that as soon as the driver exits, which
	// loses an answer that hasn't been read yet.
	stdout, output, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	cmd.Stdout = output
	err = cmd.Start()
	_ = output.Close()
	if err != nil {
		_ = stdout.Close()
		return nil, domain.NewError(domain.CodeInternal, "start driver %s: %v", id, err)
	}
	go func() {
		p.exited <- cmd.Wait()
		// Reading ends by itself unless a process the driver left behind
		// still holds the pipe.
		time.Sleep(pl.exitBudget())
		_ = stdout.Close()
	}()
	p.stdin, p.encoder, p.reader = stdin, json.NewEncoder(stdin), bufio.NewReader(stdout)
	return p, nil
}

// stop asks the driver to exit by closing its input, kills it if it doesn't
// exit within grace, and returns its exit error.
func (p *driverProcess) stop(grace time.Duration) error {
	_ = p.stdin.Close()
	var err error
	select {
	case err = <-p.exited:
	case <-time.After(grace):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
	if p.log != nil {
		p.log.flush()
	}
	return err
}

func (p *driverProcess) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.stop(0)
}

// SetReuse makes the manager keep each driver's process for later requests
// until Close, instead of starting one per request. Every official driver
// serves requests until its input ends, as the protocol requires.
func (pl *pool) SetReuse(reuse bool) { pl.reuse = reuse }

// Close stops every driver process kept for reuse, and any that is serving a
// request when that request ends.
func (pl *pool) Close() {
	pl.mu.Lock()
	procs := pl.procs
	pl.procs, pl.closed = nil, true
	pl.mu.Unlock()
	for _, p := range procs {
		_ = p.stop(pl.exitBudget())
	}
}

// checkOut takes the kept process of driver id out of the pool, or returns
// nil. A process serves one request at a time, so it leaves the pool while
// it does; a concurrent request starts its own.
func (pl *pool) checkOut(id string) *driverProcess {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	p := pl.procs[id]
	delete(pl.procs, id)
	return p
}

// checkIn returns a process to the pool after a request. A spare one,
// started for a concurrent request, or one returned after Close, is stopped.
func (pl *pool) checkIn(id string, p *driverProcess) {
	pl.mu.Lock()
	keep := !pl.closed && pl.procs[id] == nil
	if keep {
		if pl.procs == nil {
			pl.procs = map[string]*driverProcess{}
		}
		pl.procs[id] = p
	}
	pl.mu.Unlock()
	if !keep {
		go p.stop(pl.exitBudget())
	}
}
