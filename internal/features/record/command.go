// Package record turns the observations of a green job into a record.
package record

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// Exit codes.
const (
	ExitOK          = 0
	ExitNotRecorded = 1
	ExitUsage       = 2
	ExitInternal    = 3
)

// Workspace is what the command needs from the machine.
type Workspace interface {
	core.Repository
	Modified(ctx context.Context, dir string) ([]string, error)
	Origin(ctx context.Context) core.Origin
	Platform() core.Platform
	Documents(dir string) ([]string, error)
	Write(path string, data []byte) error
	Remove(path string) error
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Workspace    Workspace
	Env          func(string) (string, bool)
	Now          time.Time
	Observations string // default for --in; empty means .skipproof in the work tree
}

type options struct {
	job, in, records string
	json             bool
}

var errRefused = errors.New("not recorded")

// Run executes `skipproof record`.
// shownIssues is how many reasons fit on a screen.
const shownIssues = 10

func Run(ctx context.Context, args []string, deps Deps, stdout, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	report := func(format string, a ...any) { _, _ = fmt.Fprintf(stderr, "skipproof: record: "+format+"\n", a...) }

	var o options
	flags := flag.NewFlagSet("record", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.job, "job", "", "job identifier (required)")
	flags.StringVar(&o.in, "in", deps.Observations, "directory of observation documents")
	flags.StringVar(&o.records, "records", "", "record directory")
	flags.BoolVar(&o.json, "json", false, "print the record as JSON")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case err != nil:
		return ExitUsage
	case !core.ValidJobName(o.job) || flags.NArg() > 0:
		report("use skipproof record --job <id>")
		return ExitUsage
	}

	record, path, err := build(ctx, o, deps)
	switch {
	case errors.Is(err, errRefused), errors.Is(err, core.ErrNotGreen):
		report("%v", err)
		return ExitNotRecorded
	case err != nil:
		report("%v", err)
		return ExitInternal
	}
	if err := print(stdout, record, path, o.json); err != nil {
		report("write output: %v", err)
		return ExitInternal
	}
	return ExitOK
}

func build(ctx context.Context, o options, deps Deps) (core.Record, string, error) {
	w := deps.Workspace
	none := core.Record{}
	committed, err := core.Load(ctx, w, "HEAD")
	if err != nil {
		return none, "", err
	}
	job, ok := committed.Config.Jobs[o.job]
	if !ok {
		return none, "", fmt.Errorf("%w: job %q is not in %s", errRefused, o.job, core.ConfigPath)
	}
	// SAFETY: only the default branch may create records.
	if !core.CanRecord(w.Origin(ctx), committed.Config.DefaultBranch) {
		return none, "", fmt.Errorf("%w: records are written only from %q", errRefused, committed.Config.DefaultBranch)
	}
	if o.in == "" {
		o.in = filepath.Join(committed.Root, ".skipproof", "observations")
	}
	if o.records == "" {
		o.records = filepath.Join(committed.Root, ".skipproof", "records")
	}
	path := core.RecordPath(o.records, o.job)

	documents, consumed, err := read(w, filepath.Join(o.in, o.job))
	if err != nil {
		// Unreadable documents would block every later record.
		return none, "", errors.Join(err, discard(w, consumed))
	}
	sources, err := actionSources(ctx, w, committed)
	if err != nil {
		return none, "", err
	}
	modified, err := w.Modified(ctx, committed.Root)
	if err != nil {
		return none, "", err
	}
	record, err := core.BuildRecord(core.RecordRequest{
		Job: o.job, Config: job, Commit: committed.Commit, Now: deps.Now, Platform: w.Platform(),
		Env: core.HashEnv(job.Env, deps.Env), Modified: modified, Documents: documents,
		Tree: committed.Tree, ActionSources: sources,
	})
	if errors.Is(err, core.ErrNotGreen) {
		// SAFETY: an older record must not outlive a failure.
		if removeErr := w.Remove(path); removeErr != nil && !isMissing(removeErr) {
			return none, "", fmt.Errorf("remove the old record: %w", removeErr)
		}
		// A later attempt must not inherit this failure.
		if removeErr := discard(w, consumed); removeErr != nil {
			return none, "", removeErr
		}
	}
	if err != nil {
		return none, "", err
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return none, "", fmt.Errorf("encode record: %w", err)
	}
	if err := w.Write(path, append(data, '\n')); err != nil {
		return none, "", fmt.Errorf("save record: %w", err)
	}
	// Consumed documents would otherwise count towards the next record.
	return record, path, discard(w, consumed)
}

func discard(w Workspace, paths []string) error {
	for _, p := range paths {
		if err := w.Remove(p); err != nil {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	return nil
}

func isMissing(err error) bool { return errors.Is(err, fs.ErrNotExist) }

func read(w Workspace, dir string) ([]core.Document, []string, error) {
	paths, err := w.Documents(dir)
	if err != nil {
		return nil, nil, err
	}
	slices.Sort(paths)
	documents := []core.Document{}
	for _, p := range paths {
		data, err := w.ReadFile(p)
		if err != nil {
			return nil, paths, fmt.Errorf("read %s: %w", p, err)
		}
		var d core.Document
		if err := json.Unmarshal(data, &d); err != nil {
			return nil, paths, fmt.Errorf("parse %s: %w", p, err)
		}
		documents = append(documents, d)
	}
	return documents, paths, nil
}

// actionSources reads the files that may name a local action.
func actionSources(ctx context.Context, w Workspace, c core.Committed) ([]string, error) {
	var contents []string
	for path, entry := range c.Tree {
		// Actions can use further local actions from anywhere in the tree.
		if name := filepath.Base(path); !strings.HasPrefix(path, ".github/") && name != "action.yml" && name != "action.yaml" {
			continue
		}
		if entry.Mode == core.ModeSubmodule {
			continue // its commit is an input already; there is no blob to read
		}
		data, err := w.Blob(ctx, c.Root, entry.Hash)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		contents = append(contents, string(data))
	}
	return contents, nil
}

func print(w io.Writer, r core.Record, path string, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(r)
	}
	if _, err := fmt.Fprintf(w, "recorded %s at %.12s: %d inputs in %s\n", r.Job, r.Commit, len(r.Inputs), path); err != nil {
		return err
	}
	for n, i := range r.Issues {
		if n == shownIssues {
			_, err := fmt.Fprintf(w, "not reusable: and %d more reasons; see them all with --json\n", len(r.Issues)-n)
			return err
		}
		if _, err := fmt.Fprintf(w, "not reusable: %s %s\n", i.Code, i.Detail); err != nil {
			return err
		}
	}
	return nil
}
