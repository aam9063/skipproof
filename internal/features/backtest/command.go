// Package backtest replays past pull requests to measure what skipping would
// have saved and missed.
package backtest

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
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
	Root(ctx context.Context) (string, error)
	OriginRepository(ctx context.Context) (string, error)
	ReadFile(path string) ([]byte, error)
	Write(path string, data []byte) error
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Workspace Workspace
	// Open connects to a repository "owner/name", caching in cacheDir unless
	// refresh is set.
	Open func(ctx context.Context, repository, cacheDir string, refresh bool) (Source, error)
	Now  time.Time
}

type options struct {
	prs                  int
	repo, records, cache string
	markdown, html       string
	decide               time.Duration
	json, refresh        bool
}

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// validRepository rejects names that would change the path of an API request.
func validRepository(name string) bool {
	parts := strings.Split(name, "/")
	return repositoryName.MatchString(name) && !slices.ContainsFunc(parts, func(p string) bool {
		return strings.Trim(p, ".") == ""
	})
}

// Run executes `skipproof backtest`.
func Run(ctx context.Context, args []string, deps Deps, stdout, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "skipproof: backtest: %v\n", err)
		return code
	}
	var o options
	flags := flag.NewFlagSet("backtest", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.IntVar(&o.prs, "prs", 50, "how many merged pull requests to replay")
	flags.StringVar(&o.repo, "repo", "", "owner/name; default: $GITHUB_REPOSITORY, else the origin remote")
	flags.StringVar(&o.records, "records", "", "record directory")
	flags.StringVar(&o.cache, "cache", "", "directory for cached API responses")
	flags.BoolVar(&o.refresh, "refresh", false, "ignore cached API responses")
	flags.DurationVar(&o.decide, "decide-cost", 30*time.Second, "assumed duration of the deciding job")
	flags.BoolVar(&o.json, "json", false, "print the report as JSON")
	flags.StringVar(&o.markdown, "markdown", "", "also write the report as Markdown to this file")
	flags.StringVar(&o.html, "html", "", "also write the report as a self-contained HTML file")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case err != nil:
		return ExitUsage
	case flags.NArg() > 0:
		return fail(ExitUsage, fmt.Errorf("unexpected argument %q", flags.Arg(0)))
	case o.prs < 1 || o.decide < 0:
		return fail(ExitUsage, errors.New("--prs must be positive and --decide-cost not negative"))
	case o.repo != "" && !validRepository(o.repo):
		return fail(ExitUsage, errors.New("--repo must be owner/name"))
	}

	report, err := backtest(ctx, &o, deps, stderr)
	if err != nil {
		return fail(ExitInternal, err)
	}
	if err := emit(report, o, deps.Workspace, stdout); err != nil {
		return fail(ExitInternal, err)
	}
	return ExitOK
}

// loadJobs reads the local configuration and the records of its jobs.
func loadJobs(ctx context.Context, w Workspace, recordDir string) (core.Config, map[string]*core.Record, error) {
	root, err := w.Root(ctx)
	if err != nil {
		return core.Config{}, nil, fmt.Errorf("find the work tree: %w", err)
	}
	data, err := w.ReadFile(filepath.Join(root, core.ConfigPath))
	if err != nil {
		return core.Config{}, nil, fmt.Errorf("read %s: %w", core.ConfigPath, err)
	}
	config, err := core.ParseConfig(data)
	if err != nil {
		return core.Config{}, nil, err
	}
	if recordDir == "" {
		recordDir = filepath.Join(root, ".skipproof", "records")
	}
	records := map[string]*core.Record{}
	for _, job := range config.JobNames() {
		data, err := w.ReadFile(core.RecordPath(recordDir, job))
		if errors.Is(err, fs.ErrNotExist) {
			records[job] = nil
			continue
		}
		if err != nil {
			return core.Config{}, nil, fmt.Errorf("read the record of %s: %w", job, err)
		}
		r, err := core.ParseRecord(data, job)
		if err != nil {
			return core.Config{}, nil, err
		}
		records[job] = r
	}
	return config, records, nil
}

func backtest(ctx context.Context, o *options, deps Deps, stderr io.Writer) (Report, error) {
	config, records, err := loadJobs(ctx, deps.Workspace, o.records)
	if err != nil {
		return Report{}, err
	}
	if o.repo == "" {
		if o.repo, err = deps.Workspace.OriginRepository(ctx); err != nil {
			return Report{}, fmt.Errorf("find the repository, or pass --repo: %w", err)
		}
		if !validRepository(o.repo) {
			return Report{}, fmt.Errorf("%q is not owner/name; pass --repo", o.repo)
		}
	}
	source, err := deps.Open(ctx, o.repo, o.cache, o.refresh)
	if err != nil {
		return Report{}, err
	}
	pulls, err := source.MergedPulls(ctx, o.prs)
	if err != nil {
		return Report{}, fmt.Errorf("list pull requests: %w", err)
	}
	replay := &replayer{source: source, config: config, workflows: map[string]map[string]workflowJob{}}
	report := newReport(o.repo, deps.Now, o.decide, records)
	for i, pull := range pulls {
		// Progress is a courtesy; the report is what counts.
		_, _ = fmt.Fprintf(stderr, "skipproof: pull request %d/%d (#%d)\n", i+1, len(pulls), pull.Number)
		pr, err := replay.load(ctx, pull)
		if ctx.Err() != nil {
			return Report{}, ctx.Err()
		}
		if errors.Is(err, ErrUnavailable) {
			report.Unevaluated = append(report.Unevaluated, Unevaluated{PR: pull.Number, Why: err.Error()})
			continue
		}
		if err != nil {
			// A verdict on part of the sample would look like one on all of it.
			return Report{}, fmt.Errorf("pull request #%d: %w", pull.Number, err)
		}
		skips := core.BacktestSkips(records, pr.Base, pr.Head)
		report.add(core.SimulatePull(pr, skips, o.decide))
	}
	report.finish()
	return report, nil
}

type replayer struct {
	source    Source
	config    core.Config
	workflows map[string]map[string]workflowJob // blob hash -> jobs
}

// gate returns the configured job that would decide whether shown runs. The
// longest name wins, so that "test" does not claim "test (lint)".
func (r *replayer) gate(shown string) string {
	gate, longest := "", 0
	for _, id := range r.config.JobNames() {
		name := r.config.Jobs[id].Check
		if name == "" {
			name = id
		}
		if named(shown, name) && len(name) > longest {
			gate, longest = id, len(name)
		}
	}
	return gate
}

func (r *replayer) workflow(ctx context.Context, tree core.Tree, path string) (map[string]workflowJob, error) {
	entry, ok := tree[path]
	if !ok {
		return nil, nil // generated by GitHub, or from another repository
	}
	if jobs, ok := r.workflows[entry.Hash]; ok {
		return jobs, nil
	}
	data, err := r.source.Blob(ctx, entry.Hash)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	jobs, err := parseWorkflow(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUnavailable, path, err)
	}
	r.workflows[entry.Hash] = jobs
	return jobs, nil
}

func (r *replayer) load(ctx context.Context, pull Pull) (core.PullRequest, error) {
	pr := core.PullRequest{Number: pull.Number, FailedBase: map[string]bool{}}
	base, err := r.source.MergeBase(ctx, pull.Base, pull.Head)
	if err != nil {
		return pr, fmt.Errorf("merge base: %w", err)
	}
	if pr.Base, err = r.source.Tree(ctx, base); err != nil {
		return pr, fmt.Errorf("base tree: %w", err)
	}
	if pr.Head, err = r.source.Tree(ctx, pull.Head); err != nil {
		return pr, fmt.Errorf("head tree: %w", err)
	}
	runs, err := r.source.Runs(ctx, pull.Head)
	if err != nil {
		return pr, fmt.Errorf("workflow runs: %w", err)
	}
	slices.SortStableFunc(runs, func(a, b CIRun) int { return a.Start.Compare(b.Start) })
	seen, ran := map[string]bool{}, map[string]bool{}
	for _, run := range runs {
		if run.Event != "pull_request" {
			continue
		}
		converted, err := r.run(ctx, pr.Head, run)
		if err != nil {
			return pr, err
		}
		// Reopening, labelling or cancel-in-progress leave several runs of a
		// workflow. The first one that ran to the end is what was waited for.
		if slices.ContainsFunc(converted.Jobs, didSomething) {
			ran[run.Workflow] = true
		}
		if !seen[run.Workflow] && ranToTheEnd(converted.Jobs) {
			seen[run.Workflow] = true
			pr.Runs = append(pr.Runs, converted)
		} else {
			pr.Reruns = append(pr.Reruns, converted.Jobs...)
		}
	}
	// Leaving a workflow out would hide what it found.
	if len(pr.Runs) == 0 || len(seen) != len(ran) {
		return pr, fmt.Errorf("%w: a workflow has no finished pull_request run for its last commit", ErrUnavailable)
	}
	return pr, r.baseFailures(ctx, base, seen, pr.FailedBase)
}

// didSomething is false for a job that its own condition left out.
func didSomething(j core.JobRun) bool { return j.Conclusion != "skipped" }

// ranToTheEnd reports whether a run's first attempt did its work. Jobs that a
// failure cancelled (fail-fast) are part of that; a run that was only cancelled
// is not.
func ranToTheEnd(jobs []core.JobRun) bool {
	ran, cancelled := false, false
	for _, j := range jobs {
		switch {
		case j.Attempt > 1 || j.Conclusion == "skipped":
		case core.Failed(j.Conclusion):
			return true
		case j.Conclusion == "cancelled":
			cancelled = true
		default:
			ran = true
		}
	}
	return ran && !cancelled
}

func (r *replayer) run(ctx context.Context, head core.Tree, run CIRun) (core.WorkflowRun, error) {
	converted := core.WorkflowRun{Start: run.Start}
	if !run.Done {
		return converted, fmt.Errorf("%w: %s has not finished", ErrUnavailable, run.Workflow)
	}
	definition, err := r.workflow(ctx, head, run.Workflow)
	if err != nil {
		return converted, err
	}
	jobs, err := r.source.Jobs(ctx, run)
	if err != nil {
		return converted, fmt.Errorf("jobs: %w", err)
	}
	ordered := hasNeeds(definition)
	for _, j := range jobs {
		key, needs, found := identify(definition, j.Name)
		if !found && ordered {
			return converted, fmt.Errorf("%w: cannot tell which job of %s %q is", ErrUnavailable, run.Workflow, j.Name)
		}
		// The check of a job named after an expression is its literal part.
		gate := r.gate(j.Name)
		if job := definition[key]; gate == "" && found && job.open {
			gate = r.gate(job.name)
		}
		converted.Jobs = append(converted.Jobs, core.JobRun{
			Workflow: run.Workflow, Key: key, Name: j.Name, Needs: needs, Gate: gate,
			Conclusion: j.Conclusion, Attempt: j.Attempt, Start: j.Start, End: j.End,
		})
	}
	return converted, nil
}

// baseFailures marks the jobs that failed on the merge base and never passed
// there, in the workflows that the pull request ran.
func (r *replayer) baseFailures(ctx context.Context, base string, workflows, failed map[string]bool) error {
	runs, err := r.source.Runs(ctx, base)
	if err != nil {
		return fmt.Errorf("base runs: %w", err)
	}
	passed := map[string]bool{}
	for _, run := range runs {
		if !run.Done || !workflows[run.Workflow] {
			continue
		}
		jobs, err := r.source.Jobs(ctx, run)
		if err != nil {
			return fmt.Errorf("base jobs: %w", err)
		}
		for _, j := range jobs {
			id := core.JobRun{Workflow: run.Workflow, Name: j.Name}.ID()
			switch {
			case j.Conclusion == "success":
				passed[id] = true
			case core.Failed(j.Conclusion):
				failed[id] = true
			}
		}
	}
	for id := range passed {
		delete(failed, id)
	}
	return nil
}
