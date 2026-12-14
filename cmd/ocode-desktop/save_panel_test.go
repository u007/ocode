package main

import (
	"testing"
	"time"
)

// A second save panel must wait for the first to close: a panel requested while
// another is up never returns, and that file is lost.
func TestPromptOneAtATime(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	go promptOneAtATime(func() (string, error) {
		close(entered)
		<-release
		return "", nil
	})
	<-entered

	second := make(chan struct{})
	go promptOneAtATime(func() (string, error) {
		close(second)
		return "", nil
	})
	select {
	case <-second:
		t.Fatal("second panel opened while the first was still up")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("second panel never opened")
	}
}
