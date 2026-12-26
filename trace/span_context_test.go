package trace

import (
	"context"
	"testing"
)

type providerSpan struct {
	noopSpan
	tc TraceContext
}

func (s providerSpan) SpanContext() TraceContext { return s.tc }

func TestSpanContextFromContextPrefersActiveSpan(t *testing.T) {
	outer := TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "aaaaaaaaaaaaaaaa",
		Flags:   1,
	}
	inner := TraceContext{
		TraceID: outer.TraceID,
		SpanID:  "bbbbbbbbbbbbbbbb",
		Flags:   1,
	}
	ctx := ContextWithSpanContext(context.Background(), outer)
	ctx = ContextWithSpan(ctx, &providerSpan{tc: inner})

	got, ok := SpanContextFromContext(ctx)
	if !ok || got != inner {
		t.Fatalf("SpanContextFromContext = %+v, %v; want inner %+v", got, ok, inner)
	}
}

func TestSpanContextFromContextFallsBackToStoredContext(t *testing.T) {
	want := TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "aaaaaaaaaaaaaaaa",
		Flags:   1,
	}
	ctx := ContextWithSpanContext(context.Background(), want)
	ctx = ContextWithSpan(ctx, &noopSpan{})

	got, ok := SpanContextFromContext(ctx)
	if !ok || got != want {
		t.Fatalf("SpanContextFromContext = %+v, %v; want %+v", got, ok, want)
	}
}

func TestSpanContextFromContextRejectsProviderInvalid(t *testing.T) {
	want := TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "aaaaaaaaaaaaaaaa",
		Flags:   1,
	}
	ctx := ContextWithSpanContext(context.Background(), want)
	ctx = ContextWithSpan(ctx, &providerSpan{tc: TraceContext{TraceID: "bad"}})

	got, ok := SpanContextFromContext(ctx)
	if !ok || got != want {
		t.Fatalf("SpanContextFromContext = %+v, %v; want fallback %+v", got, ok, want)
	}
}

func TestSpanContextFromContextDoesNotUseRemoteParentContext(t *testing.T) {
	remote := TraceContext{
		TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		SpanID:  "aaaaaaaaaaaaaaaa",
		Flags:   1,
	}
	ctx := ContextWithTraceContext(context.Background(), remote)
	if got, ok := SpanContextFromContext(ctx); ok {
		t.Fatalf("SpanContextFromContext = %+v, want false", got)
	}
	if got, ok := TraceContextFromContext(ctx); !ok || got != remote {
		t.Fatalf("TraceContextFromContext = %+v, %v; want remote", got, ok)
	}
}

func TestSpanContextFromContextNilAndInvalid(t *testing.T) {
	var nilCtx context.Context
	if _, ok := SpanContextFromContext(nilCtx); ok {
		t.Fatal("nil context should have no span context")
	}
	ctx := ContextWithSpanContext(context.Background(), TraceContext{})
	if _, ok := SpanContextFromContext(ctx); ok {
		t.Fatal("invalid stored span context should be rejected")
	}
}

func TestTraceContextFromContextNil(t *testing.T) {
	var nilCtx context.Context
	if tc, ok := TraceContextFromContext(nilCtx); ok || tc.Valid() {
		t.Fatalf("TraceContextFromContext(nil) = %+v, %v", tc, ok)
	}
}
