// Package decide says whether each configured job can be skipped.
package decide

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/aam9063/skipproof/internal/core"
)

// Exit codes. Callers must treat anything but ExitOK as run.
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
	Append(path, text string) error
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Workspace Workspace
	Env       func(string) (string, bool)
	Now       time.Time
}

// Job is the decision for one job.
type Job struct {
	Job       string      `json:"job"`
	Decision  string      `json:"decision"`
	WouldSkip bool        `json:"would_skip"`
	Reason    core.Reason `json:"reason"`
	Path      string      `json:"path,omitempty"`
}

// Report is the output of the command.
type Report struct {
	SchemaVersion int    `json:"schema_version"`
	Mode          string `json:"mode"`
	Base          string `json:"base,omitempty"`
	Head          string `json:"head"`
	Jobs          []Job  `json:"jobs"`
}

type options struct {
	base, head, records, output, summary string
	json                                 bool
}

// Run executes `skipproof decide`.
func Run(ctx context.Context, args []string, deps Deps, stdout, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "skipproof: decide: %v\n", err)
		return code
	}
	var o options
	flags := flag.NewFlagSet("decide", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.base, "base", "", "base commit, reported in the output")
	flags.StringVar(&o.head, "head", "HEAD", "commit to be tested; the merge commit on pull_request")
	flags.StringVar(&o.records, "records", "", "record directory")
	flags.StringVar(&o.output, "github-output", "", "append the skip list to this file")
	flags.StringVar(&o.summary, "summary", "", "append the decisions as Markdown to this file")
	flags.BoolVar(&o.json, "json", false, "print the report as JSON")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case err != nil:
		return ExitUsage
	case flags.NArg() > 0:
		return fail(ExitUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)))
	}

	report, err := decide(ctx, o, deps)
	if err != nil {
		return fail(ExitInternal, err)
	}
	if err := write(stdout, report, o.json); err != nil {
		return fail(ExitInternal, fmt.Errorf("write output: %w", err))
	}
	if o.summary != "" {
		if err := deps.Workspace.Append(o.summary, markdown(report)); err != nil {
			return fail(ExitInternal, fmt.Errorf("write %s: %w", o.summary, err))
		}
	}
	if o.output != "" {
		if err := deps.Workspace.Append(o.output, githubOutput(report)); err != nil {
			return fail(ExitInternal, fmt.Errorf("write %s: %w", o.output, err))
		}
	}
	return ExitOK
}

func decide(ctx context.Context, o options, deps Deps) (Report, error) {
	w := deps.Workspace
	committed, err := core.Load(ctx, w, o.head)
	if err != nil {
		return Report{}, err
	}
	if o.base != "" {
		if o.base, err = w.Resolve(ctx, o.base); err != nil {
			return Report{}, fmt.Errorf("resolve --base: %w", err)
		}
	}
	if o.records == "" {
		o.records = filepath.Join(committed.Root, ".skipproof", "records")
	}
	if resolved, linkErr := filepath.EvalSymlinks(o.records); linkErr == nil {
		o.records = resolved
	}
	if o.records, err = filepath.Abs(o.records); err != nil {
		return Report{}, err
	}
	machine := core.Machine{Platform: w.Platform(), Origin: w.Origin(ctx), Env: deps.Env, Now: deps.Now}
	report := Report{
		SchemaVersion: core.SchemaVersion, Mode: committed.Config.Mode,
		Base: o.base, Head: committed.Commit, Jobs: []Job{},
	}
	for _, outcome := range core.DecideJobs(w, committed, o.records, machine, committed.Config.JobNames()) {
		d := outcome.Decision
		job := Job{Job: outcome.Job, Decision: "run", WouldSkip: d.Skips(), Reason: d.Reason(), Path: d.Path()}
		// SAFETY: shadow mode predicts and never skips.
		if committed.Config.Mode == core.ModeEnforce {
			job.Decision = d.Verdict()
		}
		report.Jobs = append(report.Jobs, job)
	}
	return report, nil
}

// githubOutput lists only the jobs to skip, so that a missing or empty output
// makes every job run.
func githubOutput(r Report) string {
	skip := []string{}
	for _, j := range r.Jobs {
		if j.Decision == "skip" {
			skip = append(skip, j.Job)
		}
	}
	// Job names are validated, so encoding cannot fail or contain a newline.
	data, err := json.Marshal(skip)
	if err != nil {
		return ""
	}
	return "skip=" + string(data) + "\n"
}

func write(w io.Writer, r Report, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	base := ""
	if r.Base != "" {
		base = fmt.Sprintf(", base %.12s", r.Base)
	}
	if _, err := fmt.Fprintf(w, "mode %s, head %.12s%s\n", r.Mode, r.Head, base); err != nil {
		return err
	}
	for _, j := range r.Jobs {
		note := ""
		if j.WouldSkip && j.Decision == "run" {
			note = " (would skip)"
		}
		if _, err := fmt.Fprintf(w, "%-4s %s: %s %s%s\n", j.Decision, j.Job, j.Reason, j.Path, note); err != nil {
			return err
		}
	}
	return nil
}

// markdown is the job summary and the pull request comment.
func markdown(r Report) string {
	var s strings.Builder
	fmt.Fprintf(&s, "### skipproof (%s mode)\n\n| Job | Decision | Why |\n|---|---|---|\n", r.Mode)
	for _, j := range r.Jobs {
		decision := j.Decision
		if j.WouldSkip && j.Decision == "run" {
			decision = "run (would skip)"
		}
		why := string(j.Reason)
		if j.Path != "" {
			why += " " + code(j.Path)
		}
		fmt.Fprintf(&s, "| %s | %s | %s |\n", j.Job, decision, why)
	}
	fmt.Fprintf(&s, "\nCommit %.12s. A skip means the recorded inputs did not change, not that nothing can fail.\n", r.Head)
	return s.String()
}

// code quotes a file name, which a pull request chooses, so that it cannot
// break the table or add markup or mentions.
func code(path string) string {
	clean := strings.Map(func(c rune) rune {
		switch {
		case c == '`' || unicode.IsControl(c):
			return '?'
		case c == '|':
			return '/'
		}
		return c
	}, path)
	return "`" + clean + "`"
}
