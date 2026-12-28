// Package handles keeps the open handles — sockets, channels, HID
// collections — that driver host calls refer to by ID. Every use holds its
// handle for as long as it runs, so closing one never releases it under a
// read or write, where the OS could hand the same number to another.
package handles

import (
	"strconv"
	"sync"

	"github.com/vladcuciureanu/betty/internal/domain"
)

// Registry holds open handles of type T by ID.
type Registry[T any] struct {
	kind   string // such as "L2CAP channel", for messages
	prefix string // ID prefix

	mu   sync.Mutex
	open map[string]*entry[T]
	next uint64
}

type entry[T any] struct {
	value T
	// Read-held while in use; Close holds it for writing.
	inUse  sync.RWMutex
	closed bool // set under the Registry lock
}

// New returns an empty registry whose IDs start with prefix. kind names the
// handles in errors, as in `L2CAP channel "x" is not open`.
func New[T any](kind, prefix string) *Registry[T] {
	return &Registry[T]{kind: kind, prefix: prefix, open: map[string]*entry[T]{}}
}

// Add registers an open handle and returns its ID.
func (r *Registry[T]) Add(value T) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.next++
	id := r.prefix + strconv.FormatUint(r.next, 10)
	r.open[id] = &entry[T]{value: value}
	return id
}

// Use runs f with the handle while holding it open. If the handle was
// closed while f ran, the error f saw came from that, and Use reports the
// handle as not open instead.
func (r *Registry[T]) Use(id string, f func(T) error) error {
	r.mu.Lock()
	e, ok := r.open[id]
	if ok {
		e.inUse.RLock()
	}
	r.mu.Unlock()
	if !ok {
		return r.NotOpen(id)
	}
	err := f(e.value)
	e.inUse.RUnlock()
	r.mu.Lock()
	closed := e.closed
	r.mu.Unlock()
	if closed {
		return r.NotOpen(id)
	}
	return err
}

// Close removes the handle. It calls wake, if not nil, to end any use still
// running, waits for those uses to return, and only then calls release.
func (r *Registry[T]) Close(id string, wake func(T), release func(T) error) error {
	r.mu.Lock()
	e, ok := r.open[id]
	if ok {
		delete(r.open, id)
		e.closed = true
	}
	r.mu.Unlock()
	if !ok {
		return r.NotOpen(id)
	}
	if wake != nil {
		wake(e.value)
	}
	e.inUse.Lock()
	defer e.inUse.Unlock()
	return release(e.value)
}

// NotOpen is the error for an ID that names no open handle.
func (r *Registry[T]) NotOpen(id string) error {
	return domain.NewError(domain.CodeNotFound, "%s %q is not open", r.kind, id)
}
