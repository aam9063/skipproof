package strace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// syscalls is everything that names a file, lists a directory, starts a process
// or reaches the network, plus the interfaces that would hide any of those.
const syscalls = "%file,%process,fchdir,getdents,getdents64,connect,bind,getsockname," +
	"sendto,sendmsg,sendmmsg,io_uring_setup,ptrace,open_by_handle_at"

// Runner runs commands under strace with the caller's standard streams.
type Runner struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Trace runs command and returns what it did and its exit code, 128+n when it
// was killed by signal n. An error means the command was not run. A trace that
// cannot be read is returned as an incomplete-trace issue.
func (r Runner) Trace(ctx context.Context, command []string, rawPath string) (events []core.Event, exit int, err error) {
	scratch, err := os.MkdirTemp("", "skipproof-")
	if err != nil {
		return nil, 0, fmt.Errorf("create scratch directory: %w", err)
	}
	defer func() {
		// A leftover directory must not replace the command's own result.
		if removeErr := os.RemoveAll(scratch); removeErr != nil && r.Stderr != nil {
			_, _ = fmt.Fprintf(r.Stderr, "skipproof: remove scratch directory: %v\n", removeErr)
		}
	}()
	if rawPath == "" {
		rawPath = filepath.Join(scratch, "trace")
	}
	cwd, err := os.Getwd()
	if err == nil {
		cwd, err = filepath.EvalSymlinks(cwd)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("working directory: %w", err)
	}

	args := []string{
		"-f", "--seccomp-bpf", "-q", "-y", "-s", "0", "-o", rawPath, "-e", "trace=" + syscalls,
		// libuv and others use io_uring when offered, which opens files without
		// system calls. Refusing it makes them fall back to traced calls.
		"-e", "inject=io_uring_setup:error=ENOSYS", "--",
	}
	//nolint:gosec // Running the user's own command is the feature; no shell is involved.
	cmd := exec.CommandContext(ctx, "strace", append(args, command...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = r.Stdin, r.Stdout, r.Stderr
	// Tool caches hide the reads they replace, so the command starts cold.
	cmd.Env = append(os.Environ(), "GOCACHE="+filepath.Join(scratch, "gocache"), "PYTHONDONTWRITEBYTECODE=1")

	signals := make(chan os.Signal, 8)
	isolate(cmd, signals)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return nil, 0, fmt.Errorf("start strace: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for waiting := true; waiting; {
		select {
		case s := <-signals:
			forward(cmd, s)
		case err = <-done:
			waiting = false
		}
	}
	// Nothing reads the channel any more: a signal must end skipproof again.
	signal.Stop(signals)
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		return nil, 0, fmt.Errorf("run strace: %w", err)
	}
	events, parseErr := parseFile(rawPath, cwd)
	// A failure without any successful execve is strace's own: it could not run
	// the command.
	if exitCode(cmd.ProcessState) != 0 && !executed(rawPath) {
		return nil, 0, errors.New("strace could not run the command")
	}
	if parseErr != nil {
		// The command ran, so report its status and mark the trace unusable.
		events = []core.Event{{Op: core.OpIssue, Issue: core.Issue{Code: core.IssueIncomplete, Detail: parseErr.Error()}}}
	}
	return events, exitCode(cmd.ProcessState), nil
}

// executed reports whether the trace shows a program starting. No log means
// strace stopped before running anything. A log that cannot be read proves
// nothing, so it counts as started.
func executed(path string) bool {
	data, err := os.ReadFile(path) //nolint:gosec // The path is ours or the one the user asked for.
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for line := range strings.Lines(string(data)) {
		if strings.Contains(line, "execve") && strings.HasSuffix(strings.TrimSpace(line), "= 0") {
			return true
		}
	}
	return false
}

func parseFile(path, cwd string) (events []core.Event, err error) {
	f, err := os.Open(path) //nolint:gosec // The path is ours or the one the user asked for.
	if err != nil {
		return nil, fmt.Errorf("open trace: %w", err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close trace: %w", closeErr)
		}
	}()
	return Parse(f, cwd)
}
