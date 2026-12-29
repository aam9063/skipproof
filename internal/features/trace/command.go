// Package trace runs a command under observation and saves what it read.
package trace

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// Exit codes used when the traced command's own code cannot be reported.
const (
	ExitUsage    = 2
	ExitInternal = 3
)

// Repo locates the work tree and its commit.
type Repo interface {
	Root(ctx context.Context) (string, error)
	Resolve(ctx context.Context, revision string) (string, error)
}

// Tracer runs a command under observation. An empty rawPath discards the raw
// trace. An error means the command was not run.
type Tracer interface {
	Trace(ctx context.Context, command []string, rawPath string) ([]core.Event, int, error)
}

// Store reads files and saves documents, creating their directory.
type Store interface {
	Write(path string, data []byte) error
	ReadFile(path string) ([]byte, error)
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Repo   Repo
	Files  core.FileSystem
	Tracer Tracer
	Store  Store
	Now    time.Time
	OutDir string // default for --out; empty means .skipproof in the work tree
	Env    func(string) (string, bool)
}

type options struct {
	job, out      string
	json, keepRaw bool
	setup         bool
	command       []string
}

func parseOptions(args []string, outDir string, stderr io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("trace", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.job, "job", "", "job identifier (required)")
	flags.StringVar(&o.out, "out", outDir, "directory for observation documents")
	flags.BoolVar(&o.json, "json", false, "print the summary as JSON")
	flags.BoolVar(&o.keepRaw, "keep-raw", false, "keep the raw strace log next to the document")
	flags.BoolVar(&o.setup, "setup", false, "this step installs dependencies and may use the network")
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	o.command = flags.Args()
	switch {
	case !core.ValidJobName(o.job):
		return o, errors.New("--job must be letters, digits, '.', '_' or '-'")
	case len(o.command) == 0:
		return o, errors.New("no command: use skipproof trace --job <id> -- <command>")
	}
	return o, nil
}

// Run executes `skipproof trace` and returns the traced command's exit code.
// The summary goes to stderr because stdout belongs to the command, which the
// Tracer runs with its own streams.
func Run(ctx context.Context, args []string, deps Deps, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	report := func(format string, a ...any) { _, _ = fmt.Fprintf(stderr, "skipproof: "+format+"\n", a...) }

	o, err := parseOptions(args, deps.OutDir, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		report("trace: %v", err)
		return ExitUsage
	}
	root, err := deps.Repo.Root(ctx)
	if err != nil {
		report("trace: find the work tree: %v", err)
		return ExitInternal
	}
	// A mistake in the repository must not stop the tests: the command still
	// runs and its observations are not reusable.
	var unknown []core.Issue
	commit, err := deps.Repo.Resolve(ctx, "HEAD")
	if err != nil {
		unknown = append(unknown, core.Issue{Code: core.IssueNoContext, Detail: err.Error()})
	}
	env, err := declaredEnv(deps, root, o.job)
	if err != nil {
		env = []core.EnvHash{}
		unknown = append(unknown, core.Issue{Code: core.IssueNoContext, Detail: err.Error()})
	}
	if o.out == "" {
		o.out = filepath.Join(root, ".skipproof", "observations")
	}
	base := filepath.Join(o.out, o.job, strconv.FormatInt(deps.Now.UnixNano(), 10))
	path, raw := base+".json", ""
	if o.keepRaw {
		raw = base + ".strace"
	}

	// SAFETY: the document says incomplete until a full result replaces it, so
	// a step that dies half way can never look like a step with fewer inputs.
	doc := core.Document{
		SchemaVersion: core.SchemaVersion, Job: o.job, ExitCode: ExitInternal,
		Commit: commit, Setup: o.setup, Env: env, Produced: []string{},
		Observations: []core.Observation{},
		Issues:       []core.Issue{{Code: core.IssueIncomplete, Detail: "the trace did not finish"}},
	}
	if err := save(deps.Store, path, doc); err != nil {
		report("trace: %v", err)
		return ExitInternal
	}

	events, exit, err := deps.Tracer.Trace(ctx, o.command, raw)
	if err != nil {
		report("trace: %v", err)
		return ExitInternal
	}
	result := core.Reduce(events, root, deps.Files)
	doc.ExitCode = exit
	doc.Observations = append(doc.Observations, result.Observations...)
	doc.Produced = append(doc.Produced, result.Produced...)
	doc.Issues = append([]core.Issue{}, result.Issues...)
	if o.setup {
		doc.Issues = core.SetupIssues(doc.Issues)
	}
	doc.Issues = append(doc.Issues, unknown...)

	// From here on the command has run, so its exit code is what matters.
	if err := save(deps.Store, path, doc); err != nil {
		report("trace: %v", err)
		return exit
	}
	if err := summarize(stderr, doc, path, o.json); err != nil {
		report("trace: write summary: %v", err)
	}
	return exit
}

// declaredEnv hashes the variables the configuration declares for the job, as
// this step sees them.
func declaredEnv(deps Deps, root, job string) ([]core.EnvHash, error) {
	data, err := deps.Store.ReadFile(filepath.Join(root, core.ConfigPath))
	if errors.Is(err, fs.ErrNotExist) {
		return []core.EnvHash{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", core.ConfigPath, err)
	}
	config, err := core.ParseConfig(data)
	if err != nil {
		return nil, err
	}
	return core.HashEnv(config.Jobs[job].Env, deps.Env), nil
}

func save(store Store, path string, doc core.Document) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode document: %w", err)
	}
	if err := store.Write(path, append(data, '\n')); err != nil {
		return fmt.Errorf("save document: %w", err)
	}
	return nil
}

func summarize(w io.Writer, doc core.Document, path string, asJSON bool) error {
	if asJSON {
		return json.NewEncoder(w).Encode(struct {
			SchemaVersion int          `json:"schema_version"`
			Document      string       `json:"document"`
			ExitCode      int          `json:"exit_code"`
			Observations  int          `json:"observations"`
			Issues        []core.Issue `json:"issues"`
		}{doc.SchemaVersion, path, doc.ExitCode, len(doc.Observations), doc.Issues})
	}
	if _, err := fmt.Fprintf(w, "skipproof: %d inputs saved to %s\n", len(doc.Observations), path); err != nil {
		return err
	}
	for _, i := range doc.Issues {
		if _, err := fmt.Fprintf(w, "skipproof: not reusable: %s %s\n", i.Code, i.Detail); err != nil {
			return err
		}
	}
	return nil
}
