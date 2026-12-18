package commands

import (
	"errors"
	"fmt"
	"strings"
	"testing"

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
