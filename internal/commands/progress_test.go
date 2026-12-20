package commands

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatETA(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "00:00:00"},
		{0, "00:00:00"},
		{1500 * time.Millisecond, "00:00:02"},
		{65 * time.Second, "00:01:05"},
		{3661 * time.Second, "01:01:01"},
	}
	for _, tc := range cases {
		if got := formatETA(tc.d); got != tc.want {
			t.Fatalf("formatETA(%s) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestProgressBarShowsBytesSpeedETA(t *testing.T) {
	var buf bytes.Buffer
	now := time.Unix(100, 0)
	p := &progressBar{
		out:   &buf,
		label: "Uploading",
		total: 10 << 20,
		now:   func() time.Time { return now },
	}
	p.start = now
	now = now.Add(2 * time.Second)
	p.Add(5 << 20)

	got := buf.String()
	for _, want := range []string{
		"Uploading",
		"5.0 MiB / 10.0 MiB",
		"50%",
		"2.5 MiB/s",
		"ETA 00:00:02",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("progress line %q missing %q", got, want)
		}
	}

	p.Finish()
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("expected newline after finish: %q", buf.String())
	}
	first := buf.String()
	p.Finish()
	if buf.String() != first {
		t.Fatalf("Finish should be idempotent")
	}
}

func TestProgressReaderTracksReads(t *testing.T) {
	var buf bytes.Buffer
	bar := newProgressBar(&buf, "Copying", 4)
	r := &progressReader{r: strings.NewReader("abcd"), bar: bar}
	if _, err := io.Copy(io.Discard, r); err != nil {
		t.Fatal(err)
	}
	bar.Finish()
	got := buf.String()
	for _, want := range []string{"Copying", "4 B / 4 B", "100%", "ETA "} {
		if !strings.Contains(got, want) {
			t.Fatalf("progress output %q missing %q", got, want)
		}
	}
}

func TestProgressBarZeroTotalNoOutput(t *testing.T) {
	var buf bytes.Buffer
	p := newProgressBar(&buf, "Uploading", 0)
	p.Add(10)
	p.Finish()
	if buf.String() != "" {
		t.Fatalf("expected no output for zero total, got %q", buf.String())
	}
}

func TestIsTerminalWriter(t *testing.T) {
	if isTerminalWriter(&bytes.Buffer{}) {
		t.Fatal("buffer should not be reported as a terminal")
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if isTerminalWriter(f) {
		t.Fatal("regular file should not be reported as a terminal")
	}
}
