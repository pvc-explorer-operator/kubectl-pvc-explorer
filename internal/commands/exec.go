package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"k8s.io/client-go/tools/remotecommand"
	utilexec "k8s.io/client-go/util/exec"
)

// ExitCodeError carries a non-zero exit code from a remote command.
type ExitCodeError struct {
	Code int
	Err  error
}

func (e *ExitCodeError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("command terminated with exit code %d", e.Code)
}

func (e *ExitCodeError) Unwrap() error { return e.Err }

func newExitCodeError(err error) (*ExitCodeError, bool) {
	var exitErr utilexec.ExitError
	if !errors.As(err, &exitErr) {
		return nil, false
	}
	code := exitErr.ExitStatus()
	if code == 0 {
		return nil, true
	}
	return &ExitCodeError{Code: code, Err: err}, true
}

func NewExecCmd(getK8s func() (*client.K8sClient, error)) *cobra.Command {
	return &cobra.Command{
		Use:   "exec <name> -- <command>",
		Short: "Execute a command in the agent pod",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]
			cmdArgs := args[1:]

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			fmt.Fprintf(cmd.ErrOrStderr(), "Exec into %s/%s...\n", ns, name)

			opts := client.ExecOptions{
				Container: "agent",
				Command:   cmdArgs,
				Stdin:     os.Stdin,
				Stdout:    os.Stdout,
				Stderr:    os.Stderr,
			}

			stdinFd := int(os.Stdin.Fd())
			if term.IsTerminal(stdinFd) && term.IsTerminal(int(os.Stdout.Fd())) {
				oldState, err := term.MakeRaw(stdinFd)
				if err != nil {
					return fmt.Errorf("set raw terminal: %w", err)
				}
				defer term.Restore(stdinFd, oldState)

				sizeQueue := newTerminalSizeQueue(int(os.Stdout.Fd()))
				defer sizeQueue.Stop()

				opts.TTY = true
				opts.TerminalSizeQueue = sizeQueue
			}

			if err := k8s.ExecInAgent(context.Background(), ns, name, opts); err != nil {
				if exitErr, ok := newExitCodeError(err); ok {
					if exitErr == nil {
						return nil
					}
					cmd.SilenceErrors = true
					cmd.SilenceUsage = true
					return exitErr
				}
				return err
			}
			return nil
		},
	}
}

type terminalSizeQueue struct {
	resizes chan remotecommand.TerminalSize
	done    chan struct{}
	sigCh   chan os.Signal
	once    sync.Once
}

func newTerminalSizeQueue(fd int) *terminalSizeQueue {
	q := &terminalSizeQueue{
		resizes: make(chan remotecommand.TerminalSize, 1),
		done:    make(chan struct{}),
		sigCh:   make(chan os.Signal, 1),
	}
	q.pushSize(fd)
	signal.Notify(q.sigCh, syscall.SIGWINCH)
	go func() {
		for {
			select {
			case <-q.done:
				return
			case <-q.sigCh:
				q.pushSize(fd)
			}
		}
	}()
	return q
}

func (q *terminalSizeQueue) pushSize(fd int) {
	width, height, err := term.GetSize(fd)
	if err != nil {
		return
	}
	size := remotecommand.TerminalSize{Width: uint16(width), Height: uint16(height)}
	select {
	case q.resizes <- size:
	default:
		// Replace a pending size with the latest one.
		select {
		case <-q.resizes:
		default:
		}
		select {
		case q.resizes <- size:
		default:
		}
	}
}

func (q *terminalSizeQueue) Next() *remotecommand.TerminalSize {
	select {
	case size := <-q.resizes:
		return &size
	case <-q.done:
		return nil
	}
}

func (q *terminalSizeQueue) Stop() {
	q.once.Do(func() {
		signal.Stop(q.sigCh)
		close(q.done)
	})
}
