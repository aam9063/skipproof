// Package explain shows why a job runs or is skipped.
package explain

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// Exit codes.
const (
	ExitOK       = 0
	ExitUsage    = 2
	ExitInternal = 3
)

// Workspace is what the command needs from the machine.
type Workspace interface {
	core.Repository
	Origin(ctx context.Context) core.Origin
	Platform() core.Platform
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Workspace Workspace
	Env       func(string) (string, bool)
	Now       time.Time
}

// Input is a recorded input that differs in the commit being explained.
type Input struct {
	Path string    `json:"path"`
	Kind core.Kind `json:"kind"`
}

// Report is the output of the command.
type Report struct {
	SchemaVersion int          `json:"schema_version"`
	Job           string       `json:"job"`
	Head          string       `json:"head"`
	Mode          string       `json:"mode"`
	Decision      string       `json:"decision"`
	WouldSkip     bool         `json:"would_skip"`
	Reason        core.Reason  `json:"reason"`
	Path          string       `json:"path,omitempty"`
	RecordCommit  string       `json:"record_commit,omitempty"`
	Inputs        int          `json:"inputs"`
	Changed       []Input      `json:"changed"`
	Issues        []core.Issue `json:"issues"`
}

// Run executes `skipproof explain <job>`.
func Run(ctx context.Context, args []string, deps Deps, stdout, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "skipproof: explain: %v\n", err)
		return code
	}
	flags := flag.NewFlagSet("explain", flag.ContinueOnError)
	flags.SetOutput(stderr)
	head := flags.String("head", "HEAD", "commit to explain")
	records := flags.String("records", "", "record directory")
	asJSON := flags.Bool("json", false, "print the report as JSON")
	// The job may come before or after the flags.
	job := ""
	if len(args) > 0 && core.ValidJobName(args[0]) {
		job, args = args[0], args[1:]
	}
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case err != nil:
		return ExitUsage
	}
	if job == "" && flags.NArg() == 1 {
		job = flags.Arg(0)
	} else if flags.NArg() > 0 {
		job = ""
	}
	if !core.ValidJobName(job) {
		return fail(ExitUsage, errors.New("use skipproof explain <job>"))
	}

	report, err := explain(ctx, deps, job, *head, *records)
	if err != nil {
		return fail(ExitInternal, err)
	}
	if err := write(stdout, report, *asJSON); err != nil {
		return fail(ExitInternal, fmt.Errorf("write output: %w", err))
	}
	return ExitOK
}

func explain(ctx context.Context, deps Deps, job, head, records string) (Report, error) {
	w := deps.Workspace
	committed, err := core.Load(ctx, w, head)
	if err != nil {
		return Report{}, err
	}
	if records == "" {
		records = filepath.Join(committed.Root, ".skipproof", "records")
	}
	if resolved, linkErr := filepath.EvalSymlinks(records); linkErr == nil {
		records = resolved
	}
	if records, err = filepath.Abs(records); err != nil {
		return Report{}, err
	}
	machine := core.Machine{Platform: w.Platform(), Origin: w.Origin(ctx), Env: deps.Env, Now: deps.Now}
	outcome := core.DecideJobs(w, committed, records, machine, []string{job})[0]
	d := outcome.Decision
	report := Report{
		SchemaVersion: core.SchemaVersion, Job: job, Head: committed.Commit, Mode: committed.Config.Mode,
		Decision: "run", WouldSkip: d.Skips(), Reason: d.Reason(), Path: d.Path(), Changed: []Input{}, Issues: []core.Issue{},
	}
	// SAFETY: shadow mode predicts and never skips.
	if committed.Config.Mode == core.ModeEnforce {
		report.Decision = d.Verdict()
	}
	if r := outcome.Record; r != nil {
		report.RecordCommit, report.Inputs = r.Commit, len(r.Inputs)
		report.Issues = append(report.Issues, r.Issues...)
		for _, in := range core.Changed(*r, committed.Tree) {
			report.Changed = append(report.Changed, Input{Path: in.Path, Kind: in.Kind})
		}
	}
	return report, nil
}

func write(w io.Writer, r Report, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	lines := []string{fmt.Sprintf("%s: %s (%s %s)", r.Job, r.Decision, r.Reason, r.Path)}
	if r.WouldSkip && r.Decision == "run" {
		lines = append(lines, "shadow mode: the job still runs")
	}
	if r.RecordCommit != "" {
		lines = append(lines, fmt.Sprintf("record from %.12s with %d inputs", r.RecordCommit, r.Inputs))
	}
	for _, i := range r.Issues {
		lines = append(lines, fmt.Sprintf("not reusable: %s %s", i.Code, i.Detail))
	}
	for _, in := range r.Changed {
		lines = append(lines, fmt.Sprintf("changed %s: %s", in.Kind, in.Path))
	}
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return err
		}
	}
	return nil
}
