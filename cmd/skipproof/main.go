// Command skipproof proves which CI jobs can be skipped.
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/aam9063/skipproof/internal/features/doctor"
	"github.com/aam9063/skipproof/internal/platform"
)

const usage = `usage: skipproof <command> [flags]

commands:
  doctor    check the environment
`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "doctor" {
		return doctor.Run(ctx, args[1:], platform.System{}, stdout, stderr)
	}
	// The exit code already reports the failure if stderr is unwritable.
	_, _ = fmt.Fprint(stderr, usage)
	return doctor.ExitUsage
}
