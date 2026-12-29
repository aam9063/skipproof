//go:build e2e && linux

package e2e

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Ctrl-C reaches skipproof and the command alike. skipproof has to survive it,
// wait for the command and keep its exit code.
func TestSignalFromATerminal(t *testing.T) {
	dir := repository(t, "cases")
	ready := filepath.Join(t.TempDir(), "ready")
	inner := binary(t) + " trace --job job --out " + t.TempDir() +
		" -- sh -c \"trap 'sleep 1; exit 7' INT; touch " + ready + "; sleep 3 & wait\""
	cmd := exec.Command("script", "-qec", inner, "/dev/null")
	cmd.Dir = dir
	keyboard, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var screen strings.Builder
	cmd.Stdout = &screen
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := io.WriteString(keyboard, "\x03"); err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	if cmd.ProcessState.ExitCode() != 7 || !strings.Contains(screen.String(), "inputs saved") {
		t.Errorf("exit %d (%v), want 7 and a saved document:\n%s", cmd.ProcessState.ExitCode(), err, screen.String())
	}
}
