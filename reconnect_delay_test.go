package main

import (
	"testing"
	"time"
)

// A connection thrown off at once (a second client with the same
// certificate) waits long before reconnecting; one that lasted, briefly.
func TestReconnectDelay(t *testing.T) {
	b := &Barnard{}
	b.setConnected(true)
	if got := b.reconnectDelay(); got != 15*time.Second {
		t.Fatalf("thrown off at once: waited %v, want 15s", got)
	}
	b.connectedAt = time.Now().Add(-time.Minute)
	if got := b.reconnectDelay(); got != 3*time.Second {
		t.Fatalf("lasted a minute: waited %v, want 3s", got)
	}
	b.connectedAt = time.Time{}
	if got := b.reconnectDelay(); got != 3*time.Second {
		t.Fatalf("never connected: waited %v, want 3s", got)
	}
}

// Leaving stops the wait at once.
func TestReconnectStopsDuringWait(t *testing.T) {
	b := &Barnard{reconnectStop: make(chan struct{})}
	b.setConnected(true)
	done := make(chan struct{})
	go func() { b.reconnectGoroutine(); close(done) }()
	b.stopReconnects()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the reconnect wait did not stop")
	}
}
