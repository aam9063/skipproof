package backtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

type fake struct {
	files map[string]string
}

func (f fake) Root(context.Context) (string, error)             { return "/w", nil }
func (f fake) OriginRepository(context.Context) (string, error) { return "o/r", nil }
func (f fake) Write(path string, data []byte) error             { f.files[path] = string(data); return nil }
func (f fake) ReadFile(path string) ([]byte, error) {
	if content, ok := f.files[path]; ok {
		return []byte(content), nil
	}
	return nil, fs.ErrNotExist
}

const workflowFile = `
jobs:
  build: {runs-on: x}
  tests:
    name: Unit tests
    needs: build
    strategy: {matrix: {v: [1, 2]}}
`

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func minutes(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }

type history struct{}

func (history) MergedPulls(context.Context, int) ([]Pull, error) {
	return []Pull{{Number: 1, Base: "base", Head: "docs"}, {Number: 2, Base: "base", Head: "code"}, {Number: 3, Base: "gone", Head: "docs"}}, nil
}

func (history) MergeBase(_ context.Context, base, _ string) (string, error) {
	if base == "gone" {
		return "", fmt.Errorf("%w: commit gone", ErrUnavailable)
	}
	return base, nil
}

func (history) Tree(_ context.Context, commit string) (core.Tree, error) {
	tree := core.Tree{
		"src/a": {Mode: "100644", Hash: "1", Size: "1"}, "docs/g": {Mode: "100644", Hash: "1", Size: "1"},
		".github/workflows/ci.yml": {Mode: "100644", Hash: "wf", Size: "1"},
	}
	switch commit {
	case "docs":
		tree["docs/g"] = core.Entry{Mode: "100644", Hash: "2", Size: "1"}
	case "code":
		tree["src/a"] = core.Entry{Mode: "100644", Hash: "2", Size: "1"}
	}
	return tree, nil
}

func (history) Runs(_ context.Context, commit string) ([]CIRun, error) {
	if commit == "base" {
		return nil, nil
	}
	id := map[string]int64{"docs": 1, "code": 2}[commit]
	return []CIRun{
		{ID: id + 100, Workflow: ".github/workflows/ci.yml", Event: "pull_request", Start: minutes(60), Done: true}, // reopened
		{ID: id, Workflow: ".github/workflows/ci.yml", Event: "pull_request", Start: t0, Done: true},
		{ID: id + 200, Workflow: ".github/workflows/ci.yml", Event: "pull_request", Start: minutes(-5), Done: true}, // cancelled
		{ID: 9, Event: "push", Start: t0, Done: true},
	}, nil
}

func (history) Jobs(_ context.Context, run CIRun) ([]Job, error) {
	if run.ID > 200 {
		return []Job{{Name: "build", Conclusion: "cancelled", Attempt: 1, Start: t0, End: t0}}, nil
	}
	return []Job{
		{Name: "build", Conclusion: "success", Attempt: 1, Start: t0, End: minutes(2)},
		{Name: "Unit tests (1)", Conclusion: "success", Attempt: 1, Start: minutes(2), End: minutes(12)},
		{Name: "Unit tests (2)", Conclusion: "failure", Attempt: 1, Start: minutes(2), End: minutes(12)},
	}, nil
}

func (history) Blob(context.Context, string) ([]byte, error) { return []byte(workflowFile), nil }

func setup(t *testing.T) fake {
	t.Helper()
	record := core.Record{
		SchemaVersion: 1, Job: "tests",
		Inputs: []core.Input{{Path: "src/a", Kind: core.KindContent, State: "x"}},
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return fake{files: map[string]string{
		"/w/.skipproof.json":               `{"schema_version":1,"jobs":{"tests":{"check":"Unit tests"},"build":{}}}`,
		"/w/.skipproof/records/tests.json": string(data),
	}}
}

func run(f fake, args ...string) (int, string, string) {
	return runWith(f, history{}, args...)
}

func runWith(f fake, source Source, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	deps := Deps{Workspace: f, Now: t0, Open: func(context.Context, string, string, bool) (Source, error) { return source, nil }}
	code := Run(context.Background(), args, deps, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestBacktest(t *testing.T) {
	f := setup(t)
	code, out, errOut := run(f, "--json", "--decide-cost", "0s", "--markdown", "/o.md", "--html", "/o.html")
	if code != 0 {
		t.Fatal(errOut)
	}
	var r Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	// Only the documentation change skips the tests, both matrix instances.
	if len(r.Pulls) != 2 || r.SkippedJobs != 2 || r.GatedJobs != 6 || len(r.Unevaluated) != 1 || r.Unevaluated[0].PR != 3 {
		t.Fatalf("%+v", r)
	}
	if r.Pulls[0].Wait != 12*time.Minute || r.Pulls[0].Simulated != 2*time.Minute || r.Pulls[1].Simulated != 12*time.Minute {
		t.Errorf("waits %+v", r.Pulls)
	}
	want := []core.Missed{{PR: 1, Job: "Unit tests (2)", Class: core.MissedUnexplained}}
	if !slices.Equal(r.Missed, want) || !strings.HasPrefix(r.Verdict(), "Do not enable") {
		t.Errorf("missed %v, %s", r.Missed, r.Verdict())
	}
	wantJobs := []JobSummary{{"build", "no record"}, {"tests", "usable"}}
	if !slices.Equal(r.Jobs, wantJobs) {
		t.Errorf("jobs %v", r.Jobs)
	}
	for path, text := range map[string]string{"/o.md": "PR #1 Unit tests (2): unexplained", "/o.html": "<li>PR #3: merge base: unavailable: commit gone</li>"} {
		if !strings.Contains(f.files[path], text) {
			t.Errorf("%s lacks %q:\n%s", path, text, f.files[path])
		}
	}
}

func TestBacktestUsageAndFailures(t *testing.T) {
	for _, args := range [][]string{{"--prs", "0"}, {"--repo", "../x"}, {"extra"}, {"--decide-cost", "-1s"}} {
		if code, _, _ := run(setup(t), args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, _ := run(fake{files: map[string]string{}}); code != ExitInternal {
		t.Errorf("no configuration: exit %d", code)
	}
	f := setup(t)
	f.files["/w/.skipproof/records/tests.json"] = "{"
	if code, _, _ := run(f); code != ExitInternal {
		t.Errorf("broken record: exit %d", code)
	}
}

func TestVerdict(t *testing.T) {
	pulls := []core.PullResult{{}}
	for after, want := range map[time.Duration]string{
		130: "Not worth it: the median wait would have grown 30%.",
		90:  "Probably not worth it: the median wait would have dropped 10%, under the 20% bar.",
		50:  "The median wait would have dropped 50%.",
	} {
		r := Report{Pulls: pulls, Before: Totals{P50: 100}, After: Totals{P50: after}}
		if got := r.Verdict(); got != want {
			t.Errorf("%d: %s", after, got)
		}
	}
}

type revoked struct{ history }

func (revoked) Tree(context.Context, string) (core.Tree, error) {
	return nil, errors.New("Bad credentials")
}

func TestAFailingAPIGivesNoReport(t *testing.T) {
	code, out, errOut := runWith(setup(t), revoked{})
	if code != ExitInternal || out != "" || !strings.Contains(errOut, "Bad credentials") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
}

func TestJobsAreMatchedToTheWorkflow(t *testing.T) {
	jobs, err := parseWorkflow([]byte(`
jobs:
  build: {name: "Build ${{ matrix.os }}"}
  unit: {name: Test}
  lint: {name: Test (lint), needs: [build]}
  any: {name: "${{ matrix.n }}"}
`))
	if err != nil {
		t.Fatal(err)
	}
	for shown, want := range map[string]string{
		"Build linux": "build", "Test (1)": "unit", "Test (lint) (2)": "lint", "Test / e2e": "unit", "any": "any",
	} {
		if got, _, found := identify(jobs, shown); got != want || !found {
			t.Errorf("%q: %q %v", shown, got, found)
		}
	}
	if _, _, found := identify(jobs, "Tests"); found || !hasNeeds(jobs) {
		t.Error("an unknown name was matched")
	}
	r := replayer{config: core.Config{Jobs: map[string]core.Job{"a": {Check: "Test"}, "b": {Check: "Test (lint)"}}}}
	if r.gate("Test (lint) (2)") != "b" || r.gate("Test (1)") != "a" || r.gate("Tests") != "" {
		t.Error("gate precedence")
	}
}

func TestMatrixNamedAfterAnExpressionIsGated(t *testing.T) {
	definition, err := parseWorkflow([]byte(`jobs: {build: {name: "Build ${{ matrix.os }}"}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := replayer{
		source:    matrixRun{},
		config:    core.Config{Jobs: map[string]core.Job{"b": {Check: "Build"}}},
		workflows: map[string]map[string]workflowJob{"wf": definition},
	}
	got, err := r.run(context.Background(), core.Tree{"ci.yml": {Hash: "wf"}}, CIRun{Workflow: "ci.yml", Done: true})
	if err != nil || len(got.Jobs) != 1 || got.Jobs[0].Gate != "b" {
		t.Fatalf("%+v %v", got, err)
	}
}

type matrixRun struct{ history }

func (matrixRun) Jobs(context.Context, CIRun) ([]Job, error) {
	return []Job{{Name: "Build linux", Conclusion: "success"}}, nil
}

func TestAFailFastRunIsNotDiscarded(t *testing.T) {
	jobs := func(conclusions ...string) (out []core.JobRun) {
		for _, c := range conclusions {
			out = append(out, core.JobRun{Attempt: 1, Conclusion: c})
		}
		return out
	}
	if !ranToTheEnd(jobs("failure", "cancelled")) || !ranToTheEnd(jobs("success", "skipped")) {
		t.Error("a run that did its work was dropped")
	}
	if ranToTheEnd(jobs("success", "cancelled")) || ranToTheEnd(jobs("skipped")) {
		t.Error("a cancelled or empty run was counted")
	}
}

type skippedWorkflow struct{ history }

func (s skippedWorkflow) Runs(ctx context.Context, commit string) ([]CIRun, error) {
	runs, err := s.history.Runs(ctx, commit)
	if commit == "base" {
		return runs, err
	}
	return append(runs, CIRun{ID: 7, Workflow: "labels.yml", Event: "pull_request", Start: t0, Done: true}), err
}

func (s skippedWorkflow) Jobs(ctx context.Context, run CIRun) ([]Job, error) {
	if run.ID == 7 {
		return []Job{{Name: "label", Conclusion: "skipped", Attempt: 1}}, nil
	}
	return s.history.Jobs(ctx, run)
}

func TestAWorkflowThatSkippedItselfKeepsThePullRequest(t *testing.T) {
	code, out, errOut := runWith(setup(t), skippedWorkflow{}, "--json")
	var r Report
	if code != ExitOK || json.Unmarshal([]byte(out), &r) != nil || len(r.Pulls) != 2 {
		t.Errorf("exit %d, %d pull requests, %s", code, len(r.Pulls), errOut)
	}
}

type baseHistory struct {
	history
	conclusions []string
}

func (baseHistory) Runs(context.Context, string) ([]CIRun, error) {
	return []CIRun{{ID: 1, Workflow: "ci.yml", Done: true}, {ID: 2, Workflow: "other.yml", Done: true}}, nil
}

func (b baseHistory) Jobs(context.Context, CIRun) (jobs []Job, err error) {
	for i, c := range b.conclusions {
		jobs = append(jobs, Job{Name: "unit", Conclusion: c, Attempt: i + 1})
	}
	return jobs, nil
}

func TestOnlyAJobThatNeverPassedIsFailingOnTheBase(t *testing.T) {
	for want, conclusions := range map[int][]string{1: {"failure"}, 0: {"failure", "success"}} {
		r := replayer{source: baseHistory{conclusions: conclusions}}
		failed := map[string]bool{}
		if err := r.baseFailures(context.Background(), "base", map[string]bool{"ci.yml": true}, failed); err != nil || len(failed) != want {
			t.Errorf("%v: %v %v", conclusions, failed, err)
		}
	}
}
