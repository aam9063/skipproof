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
// skipproof can be passed on once.
//
// Interactive runs keep the terminal's group instead. The terminal delivers its
// signals to the whole group, so skipproof only has to survive them; SIGTERM,
// which a terminal never sends, keeps its default effect.
func isolate(cmd *exec.Cmd, signals chan<- os.Signal) {
	if interactive() {
		signal.Notify(signals, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT)
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	signal.Notify(signals, forwarded...)
}

// interactive reports a controlling terminal, which exists whatever the
// standard streams are redirected to.
func interactive() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	// Nothing was written, so closing cannot lose data.
	_ = tty.Close()
	return true
}

func forward(cmd *exec.Cmd, s os.Signal) {
	sig, ok := s.(syscall.Signal)
	if !ok || cmd.SysProcAttr == nil {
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
