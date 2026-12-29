package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

// Repository reads the work tree, its history and the machine's files.
type Repository interface {
	Root(ctx context.Context) (string, error)
	Resolve(ctx context.Context, revision string) (string, error)
	Tree(ctx context.Context, dir, revision string) (Tree, error)
	Blob(ctx context.Context, dir, hash string) ([]byte, error)
	ReadFile(path string) ([]byte, error)
}

// Committed is a revision and the configuration it carries.
type Committed struct {
	Root   string
	Commit string
	Tree   Tree
	Config Config
}

// ErrNoConfig means the revision does not opt in to skipproof.
var ErrNoConfig = errors.New("the commit has no " + ConfigPath)

// Load reads a revision and its committed configuration.
func Load(ctx context.Context, repo Repository, revision string) (Committed, error) {
	var c Committed
	var err error
	if c.Root, err = repo.Root(ctx); err != nil {
		return c, fmt.Errorf("find the work tree: %w", err)
	}
	if c.Commit, err = repo.Resolve(ctx, revision); err != nil {
		return c, fmt.Errorf("resolve %q: %w", revision, err)
	}
	if c.Tree, err = repo.Tree(ctx, c.Root, c.Commit); err != nil {
		return c, fmt.Errorf("read the tree: %w", err)
	}
	entry, ok := c.Tree[ConfigPath]
	if !ok {
		return c, ErrNoConfig
	}
	data, err := repo.Blob(ctx, c.Root, entry.Hash)
	if err != nil {
		return c, fmt.Errorf("read %s: %w", ConfigPath, err)
	}
	c.Config, err = ParseConfig(data)
	return c, err
}

// RecordPath is where the record of a job lives inside a record directory.
func RecordPath(dir, job string) string { return path.Join(dir, job+".json") }

// LoadRecord returns the record of a job, or nil when there is none. A record
// that cannot be read is returned empty, which Evaluate rejects as invalid.
func LoadRecord(repo Repository, dir, job string) *Record {
	data, err := repo.ReadFile(RecordPath(dir, job))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var r Record
	if err != nil || json.Unmarshal(data, &r) != nil {
		return &Record{}
	}
	return &r
}

// committedRecord reports a record file that the evaluated commit itself
// provides, or reaches through a tracked link or submodule.
func committedRecord(tree Tree, root, file string) bool {
	if path.IsAbs(file) {
		rel, inside := strings.CutPrefix(path.Clean(file), strings.TrimSuffix(root, "/")+"/")
		if !inside {
			return false
		}
		file = rel
	}
	for p := path.Clean(file); p != "." && p != "/" && p != ".."; p = path.Dir(p) {
		if _, tracked := tree[p]; tracked {
			return true
		}
	}
	return false
}

// Outcome is the decision of one job.
type Outcome struct {
	Job      string
	Decision Decision
	Record   *Record
}

// Machine is where the jobs would run.
type Machine struct {
	Platform Platform
	Origin   Origin
	Env      func(string) (string, bool)
	Now      time.Time
}

// DecideJobs evaluates jobs of a committed revision, applying the verification
// sample. The mode is left to the caller.
func DecideJobs(repo Repository, c Committed, records string, m Machine, jobs []string) []Outcome {
	outcomes := []Outcome{}
	for _, job := range slices.Sorted(slices.Values(jobs)) {
		record := LoadRecord(repo, records, job)
		// SAFETY: a pull request must not supply the proof of its own skip.
		if record != nil && committedRecord(c.Tree, c.Root, RecordPath(records, job)) {
			record = &Record{}
		}
		d := Evaluate(c.Config, record, Situation{
			Job: job, Head: c.Tree, Now: m.Now, Platform: m.Platform,
			Env:           HashEnv(c.Config.Jobs[job].Env, m.Env),
			DefaultBranch: RunsEverything(m.Origin),
		})
		d = Sample(d, *c.Config.SamplePercent, c.Commit, job)
		outcomes = append(outcomes, Outcome{Job: job, Decision: d, Record: record})
	}
	return outcomes
}
