package main

import (
	"sync/atomic"
	"testing"
)

func TestShouldCancelWindowClose(t *testing.T) {
	tests := []struct {
		name     string
		quitting bool
		want     bool
	}{
		{name: "not quitting cancels close", quitting: false, want: true},
		{name: "quitting allows close", quitting: true, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldCancelWindowClose(tt.quitting); got != tt.want {
				t.Fatalf("shouldCancelWindowClose(%v) = %v, want %v", tt.quitting, got, tt.want)
			}
		})
	}
}

func TestHandleWindowClosing(t *testing.T) {
	tests := []struct {
		name       string
		quitting   bool
		wantHide   bool
		wantCancel bool
	}{
		{name: "not quitting hides and cancels", quitting: false, wantHide: true, wantCancel: true},
		{name: "quitting allows window close", quitting: true, wantHide: false, wantCancel: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hide, cancel bool
			handleWindowClosing(tt.quitting, func() { hide = true }, func() { cancel = true })
			if hide != tt.wantHide || cancel != tt.wantCancel {
				t.Fatalf("handleWindowClosing(%v): hide=%v cancel=%v, want hide=%v cancel=%v",
					tt.quitting, hide, cancel, tt.wantHide, tt.wantCancel)
			}
		})
	}
}

func TestHandleWindowClosingHidesBeforeCancelling(t *testing.T) {
	var calls []string
	handleWindowClosing(false, func() { calls = append(calls, "hide") }, func() { calls = append(calls, "cancel") })
	if len(calls) != 2 || calls[0] != "hide" || calls[1] != "cancel" {
		t.Fatalf("handleWindowClosing(false) calls = %v, want [hide cancel]", calls)
	}
}

func TestWindowCloseDecisionReadsQuittingAtomicBool(t *testing.T) {
	var quitting atomic.Bool
	if !shouldCancelWindowClose(quitting.Load()) {
		t.Fatal("zero-value quitting should cancel window close (hide to tray)")
	}
	quitting.Store(true)
	if shouldCancelWindowClose(quitting.Load()) {
		t.Fatal("quitting=true should not cancel window close")
	}
}
