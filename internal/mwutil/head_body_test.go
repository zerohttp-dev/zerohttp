package mwutil

import (
	"context"
	"testing"
)

func TestHeadBodyCapture(t *testing.T) {
	var nilCapture *HeadBodyCapture
	nilCapture.SetActive(true)
	if nilCapture.Active() {
		t.Fatal("nil capture must stay inactive")
	}

	capture := NewHeadBodyCapture()
	if capture.Active() {
		t.Fatal("new capture must be inactive")
	}
	capture.SetActive(true)
	if !capture.Active() {
		t.Fatal("capture must activate")
	}
	capture.SetActive(false)
	if capture.Active() {
		t.Fatal("capture must deactivate")
	}

	ctx := WithHeadBodyCapture(context.Background(), capture)
	if got := HeadBodyCaptureFromContext(ctx); got != capture {
		t.Fatalf("capture from context = %p, want %p", got, capture)
	}
	if got := HeadBodyCaptureFromContext(context.Background()); got != nil {
		t.Fatalf("capture from empty context = %p, want nil", got)
	}
}
