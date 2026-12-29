// Package platform is the only place that runs processes or calls the network.
package platform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/aam9063/skipproof/internal/features/doctor"
)

// System observes the real machine.
type System struct{}

var _ doctor.Environment = System{}

// OS returns the operating system name.
func (System) OS() string { return runtime.GOOS }

// ToolVersion returns the first line of the tool's version output.
func (System) ToolVersion(ctx context.Context, tool doctor.Tool) (string, error) {
	var cmd *exec.Cmd
	switch tool {
	case doctor.Git:
		cmd = exec.CommandContext(ctx, "git", "--version")
	case doctor.Strace:
		cmd = exec.CommandContext(ctx, "strace", "-V")
	default:
		return "", fmt.Errorf("unknown tool %q", tool)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", tool, err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return line, nil
}

// InWorkTree reports whether the current directory is in a git work tree.
func (System) InWorkTree(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree").Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("git rev-parse: %w", err)
	}
	return strings.TrimSpace(string(out)) == "true", nil
}
