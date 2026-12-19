package commands

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func outputTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	addOutputFlag(cmd, "")
	return cmd
}

func TestParseOutputFormatLenientAndStrict(t *testing.T) {
	cmd := outputTestCmd()
	if got, err := getOutputFormat(cmd); err != nil || got != "" {
		t.Fatalf("default format = %q, %v", got, err)
	}
	if err := cmd.Flags().Set("output", " WIDE "); err != nil {
		t.Fatal(err)
	}
	if got, err := getOutputFormat(cmd); err != nil || got != outputWide {
		t.Fatalf("wide format = %q, %v", got, err)
	}
	if _, err := getStructuredOutputFormat(cmd); err == nil || !strings.Contains(err.Error(), "json, yaml") {
		t.Fatalf("expected structured format error, got %v", err)
	}
	if err := cmd.Flags().Set("output", "JSON"); err != nil {
		t.Fatal(err)
	}
	if got, err := getStructuredOutputFormat(cmd); err != nil || got != outputJSON {
		t.Fatalf("json format = %q, %v", got, err)
	}
	if err := cmd.Flags().Set("output", "yaml"); err != nil {
		t.Fatal(err)
	}
	if got, err := getOutputFormat(cmd); err != nil || got != outputYAML {
		t.Fatalf("yaml format = %q, %v", got, err)
	}
	if err := cmd.Flags().Set("output", "bogus"); err != nil {
		t.Fatal(err)
	}
	if _, err := getOutputFormat(cmd); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
}

func TestWriteJSONAndYAML(t *testing.T) {
	var out bytes.Buffer
	if err := writeJSON(&out, map[string]string{"hello": "world"}); err != nil {
		t.Fatalf("writeJSON: %v", err)
	}
	if !strings.Contains(out.String(), `"hello": "world"`) || !strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("unexpected json: %q", out.String())
	}
	out.Reset()
	if err := writeYAML(&out, map[string]string{"hello": "world"}); err != nil {
		t.Fatalf("writeYAML: %v", err)
	}
	if !strings.Contains(out.String(), "hello: world") {
		t.Fatalf("unexpected yaml: %q", out.String())
	}
	// Unsupported values surface an error instead of panicking.
	if err := writeJSON(&out, make(chan int)); err == nil {
		t.Fatal("expected json marshal error")
	}
	if err := writeYAML(&out, make(chan int)); err == nil {
		t.Fatal("expected yaml marshal error")
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestWriteJSONAndYAMLPropagateWriterErrors(t *testing.T) {
	if err := writeJSON(errWriter{}, map[string]string{"a": "b"}); err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("expected json write error, got %v", err)
	}
	if err := writeYAML(errWriter{}, map[string]string{"a": "b"}); err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("expected yaml write error, got %v", err)
	}
}
