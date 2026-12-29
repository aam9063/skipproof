//go:build unix

package strace

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

var forwarded = []os.Signal{syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTERM}

// isolate puts the command in its own process group, so that a signal sent to
// skipproof can be passed on once. Interactive runs keep the terminal's group,
// which already delivers signals to every process, and are left alone: a signal
// sent only to skipproof keeps its default effect.
func isolate(cmd *exec.Cmd, signals chan<- os.Signal) {
	if isTerminal(os.Stdin) {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	signal.Notify(signals, forwarded...)
}

func forward(cmd *exec.Cmd, s os.Signal) {
	sig, ok := s.(syscall.Signal)
	if !ok {
		return
	}
	// The group may already be gone; Wait reports what happened.
	_ = syscall.Kill(-cmd.Process.Pid, sig)
}

func exitCode(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}
