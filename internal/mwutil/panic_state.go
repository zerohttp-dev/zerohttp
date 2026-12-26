package mwutil

import (
	"context"
	"sync"
)

type panicStateKey struct{}

// PanicState records the original value of a panic recovered by the recover
// middleware so that outer middleware, such as the metrics middleware, can
// report it when the inner handler returns normally after rendering a 500.
type PanicState struct {
	mu    sync.Mutex
	value any
	set   bool
}

// WithPanicState stores state in ctx.
func WithPanicState(ctx context.Context, state *PanicState) context.Context {
	return context.WithValue(ctx, panicStateKey{}, state)
}

// PanicStateFromContext returns the state stored by WithPanicState, or nil
// when none is present.
func PanicStateFromContext(ctx context.Context) *PanicState {
	state, _ := ctx.Value(panicStateKey{}).(*PanicState)
	return state
}

// Set records the original panic value. The first value recorded wins.
func (s *PanicState) Set(value any) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.set {
		s.value = value
		s.set = true
	}
	s.mu.Unlock()
}

// Value returns the recorded panic value and whether one was recorded.
func (s *PanicState) Value() (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value, s.set
}
