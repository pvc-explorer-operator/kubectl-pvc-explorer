// Package logging provides opt-in debug logging for the plugin.
package logging

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

var (
	enabled atomic.Bool

	mu     sync.Mutex
	output io.Writer = os.Stderr
)

// SetEnabled toggles debug logging globally.
func SetEnabled(v bool) {
	enabled.Store(v)
}

// Enabled reports whether debug logging is enabled.
func Enabled() bool {
	return enabled.Load()
}

// SetOutput sets the destination for debug logs. Passing nil restores stderr.
func SetOutput(w io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	if w == nil {
		w = os.Stderr
	}
	output = w
}

// Debugf writes a timestamped debug log line when debug logging is enabled.
func Debugf(format string, args ...any) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	_, _ = fmt.Fprintf(output, "%s DEBUG %s\n",
		time.Now().Format(time.RFC3339Nano),
		fmt.Sprintf(format, args...),
	)
}
