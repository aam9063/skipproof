package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
)

// Exit codes of the doctor command.
const (
	ExitOK        = 0
	ExitUnhealthy = 1
	ExitUsage     = 2
	ExitInternal  = 3
)

// Run executes `skipproof doctor` and returns its exit code.
func Run(ctx context.Context, args []string, env Environment, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print the report as JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if flags.NArg() > 0 {
		// The exit code already reports the failure if stderr is unwritable.
		_, _ = fmt.Fprintf(stderr, "doctor: unexpected argument %q\n", flags.Arg(0))
		return ExitUsage
	}

	report := Diagnose(ctx, env)
	if err := write(stdout, report, *asJSON); err != nil {
		_, _ = fmt.Fprintf(stderr, "doctor: write report: %v\n", err)
		return ExitInternal
	}
	if !report.OK {
		return ExitUnhealthy
	}
	return ExitOK
}

func write(w io.Writer, report Report, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(report)
	}
	for _, c := range report.Checks {
		if _, err := fmt.Fprintf(w, "%-4s  %-9s  %s\n", c.Status, c.Name, c.Detail); err != nil {
			return err
		}
	}
	return nil
}
