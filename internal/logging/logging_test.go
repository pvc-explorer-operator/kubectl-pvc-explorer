package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestDebugfDisabledByDefault(t *testing.T) {
	SetEnabled(false)
	var buf bytes.Buffer
	SetOutput(&buf)
	defer SetOutput(nil)

	Debugf("hidden %d", 1)
	if buf.Len() != 0 {
		t.Fatalf("expected no output when disabled, got %q", buf.String())
	}
	if Enabled() {
		t.Fatal("expected logging disabled")
	}
}

func TestDebugfEnabledWritesTimestampedLine(t *testing.T) {
	SetEnabled(true)
	defer SetEnabled(false)
	var buf bytes.Buffer
	SetOutput(&buf)
	defer SetOutput(nil)

	Debugf("request %s status %d", "GET /api/config", 200)
	got := buf.String()
	for _, want := range []string{" DEBUG ", "request GET /api/config status 200", "\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("log %q missing %q", got, want)
		}
	}
}

func TestSetOutputNilRestoresStderr(t *testing.T) {
	var buf bytes.Buffer
	SetOutput(&buf)
	SetOutput(nil)
	mu.Lock()
	got := output
	mu.Unlock()
	if got == &buf {
		t.Fatal("expected output reset away from buffer")
	}
}
