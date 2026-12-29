// Command skipproof proves which CI jobs can be skipped.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aam9063/skipproof/internal/features/doctor"
	"github.com/aam9063/skipproof/internal/features/trace"
	"github.com/aam9063/skipproof/internal/platform"
	"github.com/aam9063/skipproof/internal/platform/strace"
)

const usage = `usage: skipproof <command> [flags]

commands:
  doctor    check the environment
  trace     run a command and record what it reads
`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	system := platform.System{}
	switch command {
	case "doctor":
		return doctor.Run(ctx, args, system, stdout, stderr)
	case "trace":
		out := ""
		if temp := os.Getenv("RUNNER_TEMP"); temp != "" {
			out = filepath.Join(temp, "skipproof")
		}
		deps := trace.Deps{
			Repo: system, Files: system, Store: system, Now: time.Now(), OutDir: out,
			Tracer: strace.Runner{Stdin: os.Stdin, Stdout: stdout, Stderr: stderr},
		}
		return trace.Run(ctx, args, deps, stdout, stderr)
	default:
		// The exit code already reports the failure if stderr is unwritable.
		_, _ = fmt.Fprint(stderr, usage)
		return doctor.ExitUsage
	}
}
