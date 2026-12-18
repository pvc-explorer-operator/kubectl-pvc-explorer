package commands

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
	utilexec "k8s.io/client-go/util/exec"
)

func TestNewExitCodeError(t *testing.T) {
	remoteErr := fmt.Errorf("stream: %w", utilexec.CodeExitError{
		Err:  errors.New("command terminated with exit code 42"),
		Code: 42,
	})

	exitErr, ok := newExitCodeError(remoteErr)
	if !ok || exitErr == nil {
		t.Fatalf("expected exit code error, got ok=%v err=%v", ok, exitErr)
	}
	if exitErr.Code != 42 {
		t.Fatalf("expected code 42, got %d", exitErr.Code)
	}
	if !strings.Contains(exitErr.Error(), "command terminated with exit code 42") {
		t.Fatalf("unexpected message: %q", exitErr.Error())
	}
	if !errors.Is(exitErr, remoteErr) {
		t.Fatalf("expected wrapped error to be preserved")
	}
}

func TestNewExitCodeErrorZero(t *testing.T) {
	exitErr, ok := newExitCodeError(utilexec.CodeExitError{Code: 0})
	if !ok || exitErr != nil {
		t.Fatalf("expected zero exit to be handled as success, got ok=%v err=%v", ok, exitErr)
	}
}

func TestNewExitCodeErrorNonExit(t *testing.T) {
	if exitErr, ok := newExitCodeError(errors.New("connection refused")); ok || exitErr != nil {
		t.Fatalf("expected regular error, got ok=%v err=%v", ok, exitErr)
	}
}

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{`ls -la /data`, []string{"ls", "-la", "/data"}},
		{`echo "hello world"`, []string{"echo", "hello world"}},
		{`echo 'single quoted'`, []string{"echo", "single quoted"}},
		{`sh -c "echo \"quoted\""`, []string{"sh", "-c", `echo "quoted"`}},
		{`  spaced   args  `, []string{"spaced", "args"}},
		{`escaped\ space`, []string{"escaped space"}},
	}
	for _, tc := range cases {
		got, err := splitCommand(tc.input)
		if err != nil {
			t.Fatalf("splitCommand(%q): %v", tc.input, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("splitCommand(%q) = %#v, want %#v", tc.input, got, tc.want)
		}
	}
}

func TestSplitCommandErrors(t *testing.T) {
	for _, input := range []string{"", "   ", `echo "unterminated`, `echo 'unterminated`, `trailing\`} {
		if got, err := splitCommand(input); err == nil {
			t.Fatalf("splitCommand(%q) = %#v, expected error", input, got)
		}
	}
}

func TestExecCommandArgsValidation(t *testing.T) {
	newCmd := func(command string) *cobra.Command {
		cmd := NewExecCmd(func() (*client.K8sClient, error) { return nil, errors.New("unused") })
		if command != "" {
			if err := cmd.Flags().Set("command", command); err != nil {
				t.Fatal(err)
			}
		}
		return cmd
	}

	withFlag := newCmd("ls -la")
	if err := withFlag.Args(withFlag, []string{"demo"}); err != nil {
		t.Fatalf("--command with name should be valid: %v", err)
	}
	if err := withFlag.Args(withFlag, []string{"demo", "extra"}); err == nil {
		t.Fatal("expected error when combining --command and positional args")
	}

	withoutFlag := newCmd("")
	if err := withoutFlag.Args(withoutFlag, []string{"demo"}); err == nil {
		t.Fatal("expected error when no command is provided")
	}
	if err := withoutFlag.Args(withoutFlag, []string{"demo", "ls"}); err != nil {
		t.Fatalf("positional command should be valid: %v", err)
	}
}
