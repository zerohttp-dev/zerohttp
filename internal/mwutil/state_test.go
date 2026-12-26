package mwutil

import (
	"context"
	"testing"
)

func TestRoutePatternStateForReusesExistingState(t *testing.T) {
	base := context.Background()
	state1, ctx, added := RoutePatternStateFor(base)
	if state1 == nil || !added {
		t.Fatalf("first call: state=%v added=%v", state1, added)
	}
	state2, ctx2, added2 := RoutePatternStateFor(ctx)
	if added2 {
		t.Fatal("second call should not add a new state")
	}
	if state1 != state2 {
		t.Fatal("second call returned a different state")
	}
	if ctx2 != ctx {
		t.Fatal("second call changed the context")
	}
	state1.Set("/users/{id}")
	if got := RoutePatternStateFromContext(ctx2).Pattern(); got != "/users/{id}" {
		t.Fatalf("shared pattern = %q", got)
	}
}

func TestPanicStateFirstValueWins(t *testing.T) {
	var nilState *PanicState
	nilState.Set("ignored")
	if _, ok := nilState.Value(); ok {
		t.Fatal("nil state returned a value")
	}
	state := &PanicState{}
	if _, ok := state.Value(); ok {
		t.Fatal("empty state returned a value")
	}
	ctx := WithPanicState(context.Background(), state)
	if PanicStateFromContext(ctx) != state {
		t.Fatal("state not found in context")
	}
	state.Set("first")
	state.Set("second")
	if v, ok := state.Value(); !ok || v != "first" {
		t.Fatalf("Value = %v, %v; want first", v, ok)
	}
	if PanicStateFromContext(context.Background()) != nil {
		t.Fatal("unexpected state in background context")
	}
}

func TestRoutePatternStateNilReceiver(t *testing.T) {
	var state *RoutePatternState
	state.Set("GET /ignored")
	if got := state.Pattern(); got != "" {
		t.Fatalf("nil Pattern = %q, want empty", got)
	}
}
