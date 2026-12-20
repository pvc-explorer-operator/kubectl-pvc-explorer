package commands

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"unicode"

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
	cmd := &cobra.Command{
		Use:   "exec <name> -- <command>",
		Short: "Execute a command in the agent pod",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				return fmt.Errorf("requires an explorer name")
			}
			commandFlag, _ := cmd.Flags().GetString("command")
			if commandFlag != "" {
				if len(args) > 1 {
					return fmt.Errorf("cannot combine --command with positional command arguments")
				}
				return nil
			}
			if len(args) < 2 {
				return fmt.Errorf("requires a command: use 'exec <name> -- <command>' or '--command <cmd>'")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ns := resolveNamespace(cmd)
			name := args[0]

			commandFlag, _ := cmd.Flags().GetString("command")
			interactive := commandFlag == ""
			var cmdArgs []string
			if interactive {
				cmdArgs = args[1:]
			} else {
				parsed, err := splitCommand(commandFlag)
				if err != nil {
					return fmt.Errorf("invalid --command: %w", err)
				}
				cmdArgs = parsed
			}

			k8s, err := getK8s()
			if err != nil {
				return err
			}

			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Exec into %s/%s...\n", ns, name)

			stdin := cmd.InOrStdin()
			stdout := cmd.OutOrStdout()
			opts := client.ExecOptions{
				Container: "agent",
				Command:   cmdArgs,
				Stdin:     stdin,
				Stdout:    stdout,
				Stderr:    cmd.ErrOrStderr(),
			}

			stdinFile, stdinOK := stdin.(*os.File)
			stdoutFile, stdoutOK := stdout.(*os.File)
			if interactive && stdinOK && stdoutOK &&
				term.IsTerminal(int(stdinFile.Fd())) &&
				term.IsTerminal(int(stdoutFile.Fd())) {
				oldState, err := term.MakeRaw(int(stdinFile.Fd()))
				if err != nil {
					return fmt.Errorf("set raw terminal: %w", err)
				}
				defer func() { _ = term.Restore(int(stdinFile.Fd()), oldState) }()

				sizeQueue := newTerminalSizeQueue(int(stdoutFile.Fd()))
				defer sizeQueue.Stop()

				opts.TTY = true
				opts.TerminalSizeQueue = sizeQueue
			}

			ctx, cancel, err := commandContext(cmd)
			if err != nil {
				return err
			}
			defer cancel()
			defer cancel()

			if err := k8s.ExecInAgent(ctx, ns, name, opts); err != nil {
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
	cmd.Flags().String("command", "", "Run a command string non-interactively without a TTY")
	return cmd
}

func splitCommand(command string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote rune
	escaped := false
	inToken := false

	flush := func() {
		if inToken {
			args = append(args, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	for _, r := range command {
		switch {
		case escaped:
			cur.WriteRune(r)
			inToken = true
			escaped = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' {
				escaped = true
			} else {
				cur.WriteRune(r)
				inToken = true
			}
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == '\\':
			escaped = true
			inToken = true
		case unicode.IsSpace(r):
			flush()
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing escape character")
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated %c quote", quote)
	}
	flush()
	if len(args) == 0 {
		return nil, fmt.Errorf("command is empty")
	}
	return args, nil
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
