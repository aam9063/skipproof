package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Platform identifies the machine a job passed on.
type Platform struct {
	OS    string `json:"os"`
	Arch  string `json:"arch"`
	Image string `json:"image"`
}

// EnvHash is the hash of one declared environment variable. Values are never
// stored.
type EnvHash struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// Input is an observation together with the state it had when the job passed.
type Input struct {
	Path  string `json:"path"`
	Kind  Kind   `json:"kind"`
	State string `json:"state"`
}

// Record is proof that a job passed with a given set of inputs.
type Record struct {
	SchemaVersion int       `json:"schema_version"`
	Job           string    `json:"job"`
	Commit        string    `json:"commit"`
	CreatedAt     time.Time `json:"created_at"`
	Platform      Platform  `json:"platform"`
	Env           []EnvHash `json:"env"`
	Inputs        []Input   `json:"inputs"`
	Issues        []Issue   `json:"issues"`
}

// Issue codes found when building a record.
const (
	IssueUntrackedInput = "untracked-input"
	IssueMissingStep    = "missing-traced-step"
	IssueOtherCommit    = "trace-from-another-commit"
	IssueNoInputs       = "no-inputs"
	IssueModifiedInput  = "modified-input"
	IssueEnvDiffers     = "environment-differs-between-steps"
	IssueNoImage        = "unknown-runner-image"
)

// ErrNotGreen means the job did not pass, so there is nothing to record.
var ErrNotGreen = errors.New("a traced step failed")

// RecordRequest is what a record is built from.
type RecordRequest struct {
	Job           string
	Config        Job
	Commit        string
	Now           time.Time
	Platform      Platform
	Env           []EnvHash  // as the record step sees it
	Modified      []string   // tracked files that differ from Commit in the work tree
	Documents     []Document // in the order the steps ran
	Tree          Tree
	ActionSources []string // content of the files that may use local actions
}

// BuildRecord turns the documents of a green job into a record. A record with
// issues is still built, so that it replaces an older reusable one.
func BuildRecord(req RecordRequest) (Record, error) {
	record := Record{
		SchemaVersion: SchemaVersion, Job: req.Job, Commit: req.Commit, CreatedAt: req.Now.UTC(),
		Platform: req.Platform, Env: req.Env, Inputs: []Input{}, Issues: []Issue{},
	}
	issues := map[Issue]bool{}
	// Each observation maps to whether some step saw it before any earlier step
	// had produced it, in which case production cannot explain it.
	observed := map[Observation]bool{}
	produced := pathSet{}
	if len(req.Documents) < req.Config.TracedSteps {
		issues[Issue{Code: IssueMissingStep, Detail: fmt.Sprintf("%d of %d", len(req.Documents), req.Config.TracedSteps)}] = true
	}
	modified := map[string]bool{}
	for _, p := range req.Modified {
		modified[p] = true
	}
	for _, d := range req.Documents {
		if d.SchemaVersion != SchemaVersion || d.Job != req.Job {
			return Record{}, fmt.Errorf("observation document for job %q, schema %d does not belong here", d.Job, d.SchemaVersion)
		}
		for _, i := range d.Issues {
			issues[i] = true
		}
		// An unfinished trace keeps a placeholder exit code.
		if d.ExitCode != 0 && !slices.ContainsFunc(d.Issues, func(i Issue) bool { return i.Code == IssueIncomplete }) {
			return Record{}, ErrNotGreen
		}
		if d.Commit != req.Commit {
			issues[Issue{Code: IssueOtherCommit, Detail: d.Commit}] = true
		}
		if !slices.Equal(d.Env, req.Env) {
			issues[Issue{Code: IssueEnvDiffers}] = true
		}
		for _, o := range d.Observations {
			observed[o] = observed[o] || !produced.covers(o.Path)
			// SAFETY: a file that differs from the commit was not the committed
			// one, unless an earlier traced step made it from recorded inputs.
			if (o.Kind == KindContent || o.Kind == KindExists) && modified[o.Path] && !produced.covers(o.Path) {
				issues[Issue{Code: IssueModifiedInput, Detail: o.Path}] = true
			}
		}
		for _, p := range d.Produced {
			produced[p] = true
		}
	}
	index := newIndex(req.Tree)
	for _, o := range alwaysInputs(req.Tree, req.ActionSources) {
		observed[o] = true
	}
	if req.Platform.Image == "" {
		issues[Issue{Code: IssueNoImage}] = true
	}
	for o, unexplained := range observed {
		if isGitMetadata(o) {
			continue
		}
		tracked := index.mode(o.Path) != ""
		if !tracked && o.Kind != KindAbsent && !unexplained {
			continue // an earlier traced step created it from recorded inputs
		}
		if d, ok := declared(o.Path, req.Config.Dependencies); ok && !tracked {
			lockfile := Input{Path: d.Lockfile, Kind: KindContent, State: index.state(Observation{Path: d.Lockfile, Kind: KindContent})}
			if lockfile.State == "" {
				issues[Issue{Code: IssueUntrackedInput, Detail: d.Lockfile}] = true
			} else if !slices.Contains(record.Inputs, lockfile) {
				record.Inputs = append(record.Inputs, lockfile)
			}
			continue
		}
		state := index.state(o)
		if state == "" {
			if o.Kind == KindAbsent && !unexplained {
				continue
			}
			issues[Issue{Code: IssueUntrackedInput, Detail: o.Path}] = true
			continue
		}
		input := Input{Path: o.Path, Kind: o.Kind, State: state}
		if !slices.Contains(record.Inputs, input) {
			record.Inputs = append(record.Inputs, input)
		}
	}
	if len(record.Inputs) == 0 {
		issues[Issue{Code: IssueNoInputs}] = true
	}
	slices.SortFunc(record.Inputs, func(a, b Input) int {
		return strings.Compare(a.Path+"\x00"+string(a.Kind), b.Path+"\x00"+string(b.Kind))
	})
	for i := range issues {
		record.Issues = append(record.Issues, i)
	}
	slices.SortFunc(record.Issues, func(a, b Issue) int { return strings.Compare(a.Code+a.Detail, b.Code+b.Detail) })
	return record, nil
}

// pathSet holds paths together with everything below them.
type pathSet map[string]bool

func (s pathSet) covers(p string) bool {
	for ; p != "." && p != "/"; p = path.Dir(p) {
		if s[p] {
			return true
		}
	}
	return s["."]
}

func within(p string, directories []string) bool {
	for _, d := range directories {
		if d == "." || p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

func declared(p string, dependencies []Dependencies) (Dependencies, bool) {
	for _, d := range dependencies {
		if within(p, []string{d.Path}) {
			return d, true
		}
	}
	return Dependencies{}, false
}

var localAction = regexp.MustCompile(`uses:\s*['"]?\./([^\s'"#@]*)`)

// alwaysInputs are the workflows, the local actions and the configuration,
// which change what a job does without the job reading them.
func alwaysInputs(tree Tree, workflows []string) []Observation {
	roots := []string{".github"}
	for _, w := range workflows {
		for _, m := range localAction.FindAllStringSubmatch(w, -1) {
			if root := path.Clean("./" + m[1]); root != "." {
				roots = append(roots, root)
			} else {
				// An action at the repository root: its definition is what names it.
				roots = append(roots, "action.yml", "action.yaml")
			}
		}
	}
	observations := []Observation{{Path: ConfigPath, Kind: KindContent}}
	directories := map[string]bool{}
	for p := range tree {
		if !within(p, roots) {
			continue
		}
		observations = append(observations, Observation{Path: p, Kind: KindContent})
		for d := path.Dir(p); d != "." && within(d, roots); d = path.Dir(d) {
			directories[d] = true
		}
	}
	for d := range directories {
		observations = append(observations, Observation{Path: d, Kind: KindListing})
	}
	return observations
}

// ParseRecord reads a stored record of job.
func ParseRecord(data []byte, job string) (*Record, error) {
	var r Record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("record of %s: %w", job, err)
	}
	if r.SchemaVersion != SchemaVersion || r.Job != job {
		return nil, fmt.Errorf("record of %s: it is for job %q with schema %d", job, r.Job, r.SchemaVersion)
	}
	return &r, nil
}
