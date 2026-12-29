// Package fetch downloads the records that the default branch published.
package fetch

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// Exit codes. Callers must run every job after anything but ExitOK.
const (
	ExitOK       = 0
	ExitUsage    = 2
	ExitInternal = 3
)

// Artifact is the name under which records are published.
const Artifact = "skipproof-records"

// maxRecord bounds what one record of an archive may expand to.
const maxRecord = 64 << 20

// Run is a workflow run as the API describes it.
type Run struct {
	ID         int64
	Event      string
	Branch     string
	Repository string // owner/name of the repository the code came from
}

// Source reads the runs of one repository.
type Source interface {
	// Runs lists the latest finished runs of a workflow file on a branch,
	// newest first.
	Runs(ctx context.Context, workflow, branch string) ([]Run, error)
	// Archive returns the zip of the named artifact of a run, or nil.
	Archive(ctx context.Context, run int64, name string) ([]byte, error)
}

// Workspace is what the command needs from the machine.
type Workspace interface {
	Root(ctx context.Context) (string, error)
	ReadFile(path string) ([]byte, error)
	Write(path string, data []byte) error
}

// Deps are the parts of the machine the command uses.
type Deps struct {
	Workspace Workspace
	Env       func(string) (string, bool)
	Open      func(ctx context.Context, repository string) (Source, error)
}

type options struct {
	out, repo, workflow string
}

// Command executes `skipproof fetch`.
func Command(ctx context.Context, args []string, deps Deps, stdout, stderr io.Writer) int {
	// The exit code already reports the failure if stderr is unwritable.
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "skipproof: fetch: %v\n", err)
		return code
	}
	env := func(name string) string { v, _ := deps.Env(name); return v }
	var o options
	flags := flag.NewFlagSet("fetch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&o.out, "out", "", "directory to put the records in (required)")
	flags.StringVar(&o.repo, "repo", env("GITHUB_REPOSITORY"), "owner/name")
	flags.StringVar(&o.workflow, "workflow", workflowFile(env("GITHUB_WORKFLOW_REF")), "workflow file that publishes records")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return ExitOK
	case err != nil:
		return ExitUsage
	case flags.NArg() > 0 || o.out == "" || o.repo == "" || o.workflow == "":
		return fail(ExitUsage, errors.New("use skipproof fetch --out <dir> [--repo owner/name] [--workflow ci.yml]"))
	}
	message, err := fetch(ctx, o, deps)
	if err != nil {
		return fail(ExitInternal, err)
	}
	if _, err := fmt.Fprintln(stdout, message); err != nil {
		return fail(ExitInternal, err)
	}
	return ExitOK
}

// workflowFile takes "ci.yml" out of "o/r/.github/workflows/ci.yml@ref".
func workflowFile(ref string) string {
	path, _, _ := strings.Cut(ref, "@")
	if path == "" {
		return ""
	}
	return path[strings.LastIndexByte(path, '/')+1:]
}

// trusted are the events that run the code of the branch they name. A pull
// request never is, whatever its branch is called.
var trusted = []string{"push", "schedule", "workflow_dispatch"}

func fetch(ctx context.Context, o options, deps Deps) (string, error) {
	root, err := deps.Workspace.Root(ctx)
	if err != nil {
		return "", fmt.Errorf("find the work tree: %w", err)
	}
	data, err := deps.Workspace.ReadFile(filepath.Join(root, core.ConfigPath))
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("no %s", core.ConfigPath)
	}
	if err != nil {
		return "", err
	}
	config, err := core.ParseConfig(data)
	if err != nil {
		return "", err
	}
	source, err := deps.Open(ctx, o.repo)
	if err != nil {
		return "", err
	}
	runs, err := source.Runs(ctx, o.workflow, config.DefaultBranch)
	if err != nil {
		return "", fmt.Errorf("list runs: %w", err)
	}
	for _, run := range runs {
		// SAFETY: only the default branch of this repository may publish records.
		if !slices.Contains(trusted, run.Event) || run.Branch != config.DefaultBranch || !strings.EqualFold(run.Repository, o.repo) {
			continue
		}
		archive, err := source.Archive(ctx, run.ID, Artifact)
		if err != nil {
			return "", fmt.Errorf("download the records of run %d: %w", run.ID, err)
		}
		if archive == nil {
			continue
		}
		n, err := unpack(archive, config, o.out, deps.Workspace)
		if err != nil {
			return "", fmt.Errorf("records of run %d: %w", run.ID, err)
		}
		return fmt.Sprintf("skipproof: %d record(s) from run %d of %s", n, run.ID, config.DefaultBranch), nil
	}
	return fmt.Sprintf("skipproof: no records published on %s yet", config.DefaultBranch), nil
}

// unpack writes the records of configured jobs and nothing else, so that no
// name in the archive chooses where a file goes. It writes only after every
// record in the archive was read.
func unpack(archive []byte, config core.Config, out string, w Workspace) (int, error) {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return 0, err
	}
	records := map[string][]byte{}
	for _, job := range config.JobNames() {
		path := core.RecordPath(out, job)
		file, err := reader.Open(filepath.Base(path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		data, err := io.ReadAll(io.LimitReader(file, maxRecord+1))
		if err = errors.Join(err, file.Close()); err != nil {
			return 0, err
		}
		if len(data) > maxRecord {
			return 0, fmt.Errorf("the record of %s is too large", job)
		}
		if _, err := core.ParseRecord(data, job); err != nil {
			return 0, err
		}
		records[path] = data
	}
	for path, data := range records {
		if err := w.Write(path, data); err != nil {
			return 0, err
		}
	}
	return len(records), nil
}
