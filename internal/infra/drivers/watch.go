package drivers

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// Watch asks the installed drivers, in turn, to push changes to property of
// deviceID. The first driver that sends an event owns the watch: Watch calls
// onChange with the devices, updated by each event, until the driver ends
// the watch, onChange fails, or ctx ends. handled is false when no driver
// sent an event, so the caller can poll instead.
func (m *Manager) Watch(ctx context.Context, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (handled bool, err error) {
	installed, err := m.List()
	if err != nil {
		return false, err
	}
	candidates := candidates(devices, deviceID)
	for _, item := range installed {
		if !matchesAny(item.Match, candidates) {
			continue
		}
		handled, err := m.watchOne(ctx, item, devices, deviceID, property, onChange)
		if handled || ctx.Err() != nil {
			return handled, err
		}
		if err != nil {
			m.driverError(ctx, item.ID, "watch "+property, err)
		}
		// A driver that refuses or fails before its first event leaves the
		// watch to the next driver, or to polling.
	}
	return false, nil
}

// watchOne runs one watch request on its own driver process, which ends with
// the watch.
func (m *Manager) watchOne(ctx context.Context, item protocol.Manifest, devices []domain.Device, deviceID, property string, onChange func([]domain.Device) error) (bool, error) {
	p, err := m.start(item)
	if err != nil {
		return false, err
	}
	defer p.kill()
	stop := context.AfterFunc(ctx, func() { _ = p.cmd.Process.Kill() })
	defer stop()
	request := protocol.Request{Protocol: protocol.Version, Type: protocol.TypeRequest, ID: "watch", Method: protocol.MethodWatch, DeviceID: deviceID, Property: property, Devices: wireDevices(devices), Host: m.hostInfo()}
	session := newHostSession(request.Devices)
	defer m.closeSession(session)
	if err := p.encoder.Encode(request); err != nil {
		return false, driverFailure(item, "write request: %v", err)
	}
	// A driver that takes the watch sends the current value at once; one
	// that stays silent is stopped, so the watch passes on.
	var silent atomic.Bool
	firstEvent := time.AfterFunc(m.inspectBudget(), func() {
		silent.Store(true)
		_ = p.cmd.Process.Kill()
	})
	defer firstEvent.Stop()
	handled := false
	response, err := m.messages(ctx, p, item, session, func(event protocol.Response) error {
		m.relayWarnings(ctx, item.ID, event.Enrichments)
		if _, reported := event.Enrichments[deviceID].Properties[property]; reported {
			// The driver now reports this property. Its new value replaces
			// the last one even when it is only an estimate: the last one is
			// out of date, however exact it was.
			devices = domain.ForgetProperty(devices, deviceID, property)
		}
		devices = domain.ApplyEnrichments(devices, domainEnrichments(item.ID, event.Enrichments))
		handled = true
		firstEvent.Stop()
		if err := onChange(devices); err != nil {
			return changeFailed{err}
		}
		return nil
	}).await(request.ID)
	var failed changeFailed
	switch {
	case silent.Load():
		return false, driverFailure(item, "sent no event within %s of a watch", m.inspectBudget())
	case errors.As(err, &failed):
		return true, failed.err
	case errors.Is(err, io.EOF) && ctx.Err() != nil:
		return handled, nil
	case errors.Is(err, io.EOF):
		return handled, driverFailure(item, "exited during a watch")
	case err != nil:
		return handled, driverFailure(item, "%v", err)
	}
	_, err = checkResponse(item, response)
	if !handled && err != nil && domain.AsError(err).Code == domain.CodeUnsupported {
		// An older driver that knows no watch method.
		return false, nil
	}
	return handled, err
}

// changeFailed carries the watch caller's own error through the exchange.
type changeFailed struct{ err error }

func (c changeFailed) Error() string { return c.err.Error() }
