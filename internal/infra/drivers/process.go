package drivers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// Limits on a driver process. Drivers are trusted code, but a buggy one must
// not be able to hang Betty, exhaust its memory, or outlive the command.
const (
	// maxMessageSize bounds one protocol message read from a driver.
	maxMessageSize = 4 << 20
	// maxManifestSize bounds the output of "driver --manifest".
	maxManifestSize = 64 << 10
	// defaultInspectTimeout bounds each driver's inspect, so that one slow
	// driver cannot consume the whole command's budget.
	defaultInspectTimeout = 5 * time.Second
	// defaultManifestTimeout bounds "driver --manifest".
	defaultManifestTimeout = 5 * time.Second
	// defaultExitGrace is how long a driver may take to exit after its
	// response before Betty kills it.
	defaultExitGrace = 2 * time.Second
	// channelCloseTimeout bounds closing a channel a driver left open.
	channelCloseTimeout = 2 * time.Second
)

// call runs one request against a driver process. A positive timeout bounds
// this driver alone; the caller's context still bounds the whole command.
func (m *Manager) call(ctx context.Context, item protocol.Manifest, request protocol.Request, timeout time.Duration) (protocol.Response, error) {
	callCtx, cancel := ctx, context.CancelFunc(func() {})
	if timeout > 0 {
		callCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	response, err := m.exchange(callCtx, item, request)
	if err == nil {
		return response, nil
	}
	if ctx.Err() != nil {
		// The command itself was cancelled or ran out of time.
		return response, ctx.Err()
	}
	if callCtx.Err() != nil {
		return response, domain.NewError(domain.CodeTimeout, "driver %s did not respond within %s", item.ID, timeout)
	}
	return response, err
}

// start runs the driver item.
func (m *Manager) start(item protocol.Manifest) (*driverProcess, error) {
	return m.pool.start(item.ID, m.driverPath(item.ID))
}

func (m *Manager) exchange(ctx context.Context, item protocol.Manifest, request protocol.Request) (protocol.Response, error) {
	if !m.reuse {
		p, err := m.start(item)
		if err != nil {
			return protocol.Response{}, err
		}
		response, err := m.serve(ctx, p, item, request)
		if err != nil {
			p.kill()
			return response, err
		}
		// The response is complete. Ask the driver to exit, and kill it if it
		// doesn't exit promptly; its answer still stands.
		if exitErr := p.stop(m.exitBudget()); exitErr != nil && ctx.Err() == nil && !isKilled(exitErr) {
			return response, driverFailure(item, "exited with an error after responding: %v", exitErr)
		}
		return checkResponse(item, response)
	}
	for attempt := 0; ; attempt++ {
		p := m.checkOut(item.ID)
		fresh := p == nil
		if fresh {
			var err error
			if p, err = m.start(item); err != nil {
				return protocol.Response{}, err
			}
		}
		response, err := m.serve(ctx, p, item, request)
		if err != nil {
			p.kill()
			// A reused driver that has exited since its last request gets one
			// fresh start.
			if !fresh && attempt == 0 && ctx.Err() == nil && errors.Is(err, errDriverGone) {
				continue
			}
			return response, err
		}
		m.checkIn(item.ID, p)
		return checkResponse(item, response)
	}
}

// errDriverGone marks a driver that exited, or closed its output, before it
// answered a request.
var errDriverGone = errors.New("exited without responding")

// gone reports a driver that is no longer serving requests.
func gone(item protocol.Manifest, format string, args ...any) error {
	err := domain.NewError(domain.CodeInternal, "driver %s: %s", item.ID, fmt.Sprintf(format, args...))
	err.Cause = errDriverGone
	return err
}

// serve sends one request to a running driver and returns its response,
// answering host calls on the way. It kills the process if ctx ends first.
func (m *Manager) serve(ctx context.Context, p *driverProcess, item protocol.Manifest, request protocol.Request) (protocol.Response, error) {
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	session := newHostSession(request.Devices)
	defer m.closeSession(session)
	if err := p.encoder.Encode(request); err != nil {
		return protocol.Response{}, gone(item, "write request: %v", err)
	}
	response, err := m.messages(ctx, p, item, session, nil).await(request.ID)
	if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
		return response, gone(item, "exited without responding")
	}
	if err != nil {
		return response, driverFailure(item, "%v", err)
	}
	return response, nil
}

// messages talks to the driver process p for one request, answering its
// host calls within session.
func (m *Manager) messages(ctx context.Context, p *driverProcess, item protocol.Manifest, session *hostSession, event func(protocol.Response) error) exchange {
	return exchange{
		next: func() ([]byte, error) { return readMessage(p.reader, maxMessageSize) },
		host: func(call protocol.Message) error {
			return p.encoder.Encode(m.hostReply(ctx, item, call, session))
		},
		event: event,
	}
}

// isKilled reports whether a driver's exit error is Betty's own kill after
// the exit grace period.
func isKilled(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && !exit.Exited()
}

func checkResponse(item protocol.Manifest, response protocol.Response) (protocol.Response, error) {
	if response.Protocol != protocol.Version {
		return response, driverFailure(item, "returned protocol %d", response.Protocol)
	}
	if response.Error != "" {
		code := domain.CodeInternal
		if response.ErrorCode != "" {
			code = driverErrorCode(response.ErrorCode)
		}
		err := domain.NewError(code, "driver %s: %s", item.ID, response.Error)
		err.Details = response.Details
		return response, err
	}
	return response, nil
}

func (m *Manager) hostReply(ctx context.Context, item protocol.Manifest, request protocol.Message, session *hostSession) protocol.Message {
	result, err := m.handleHost(ctx, item, request, session)
	reply := protocol.Message{Protocol: protocol.Version, Type: protocol.TypeHostResponse, ID: request.ID, Result: result}
	if err != nil {
		hostErr := domain.AsError(hostCallError(err))
		reply.Error = hostErr.Message
		reply.ErrorCode = string(hostErr.Code)
		reply.Details = hostErr.Details
	}
	return reply
}

// hostCallError gives a bare context error the code a driver can act on: a
// read that waited out its timeout_ms is a timeout, not a host bug.
func hostCallError(err error) error {
	var typed *domain.Error
	switch {
	case errors.As(err, &typed):
		return err
	case errors.Is(err, context.DeadlineExceeded):
		return domain.NewError(domain.CodeTimeout, "the host call timed out")
	case errors.Is(err, context.Canceled):
		return domain.NewError(domain.CodeCanceled, "the host call was canceled")
	}
	return err
}

func driverFailure(item protocol.Manifest, format string, args ...any) error {
	return domain.NewError(domain.CodeInternal, "driver %s: %s", item.ID, fmt.Sprintf(format, args...))
}

// readMessage reads one newline-terminated protocol message of at most limit
// bytes, skipping blank lines. It returns io.EOF when input ends cleanly.
func readMessage(r *bufio.Reader, limit int) ([]byte, error) {
	var message []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(message)+len(chunk) > limit {
			return nil, fmt.Errorf("message exceeds %d bytes", limit)
		}
		message = append(message, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if len(bytes.TrimSpace(message)) > 0 {
			return message, nil
		}
		if err != nil {
			return nil, io.EOF
		}
		message = message[:0]
	}
}

// readManifest runs "driver --manifest" with a deadline and an output limit.
// A failure means path is not a working driver, which is a usage error,
// unless the driver ran out of time or the caller gave up on it.
func readManifest(ctx context.Context, path string) (protocol.Manifest, error) {
	runCtx, cancel := context.WithTimeout(ctx, defaultManifestTimeout)
	defer cancel()
	manifest, err := runManifest(runCtx, path)
	if err != nil && ctx.Err() != nil {
		return manifest, ctx.Err()
	}
	if err != nil && runCtx.Err() != nil {
		return manifest, domain.NewError(domain.CodeTimeout, "%s did not print its manifest within %s", path, defaultManifestTimeout)
	}
	var typed *domain.Error
	if err != nil && !errors.As(err, &typed) {
		e := domain.NewError(domain.CodeUsage, "%s is not a Betty driver: %v", path, err)
		e.Cause = err
		return manifest, e
	}
	return manifest, err
}

func runManifest(ctx context.Context, path string) (protocol.Manifest, error) {
	var manifest protocol.Manifest
	cmd := exec.CommandContext(ctx, path, "--manifest")
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return manifest, err
	}
	if err := cmd.Start(); err != nil {
		return manifest, fmt.Errorf("read driver manifest: %w", err)
	}
	output, readErr := io.ReadAll(io.LimitReader(stdout, maxManifestSize+1))
	if len(output) > maxManifestSize {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return manifest, fmt.Errorf("driver manifest exceeds %d bytes", maxManifestSize)
	}
	if err := cmd.Wait(); err != nil {
		return manifest, fmt.Errorf("read driver manifest: %w", err)
	}
	if readErr != nil {
		return manifest, fmt.Errorf("read driver manifest: %w", readErr)
	}
	if err := json.Unmarshal(output, &manifest); err != nil {
		return manifest, fmt.Errorf("invalid driver manifest: %w", err)
	}
	return manifest, nil
}
