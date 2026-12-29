package core

import (
	"slices"
	"testing"
	"time"
)

func at(minutes int) time.Time { return now.Add(time.Duration(minutes) * time.Minute) }

func job(name string, start, end int, needs ...string) JobRun {
	return JobRun{Key: name, Name: name, Needs: needs, Gate: name, Conclusion: "success", Attempt: 1, Start: at(start), End: at(end)}
}

func TestSimulatePullUsesTheJobGraph(t *testing.T) {
	lint, unit, e2e := job("lint", 0, 2), job("unit", 0, 10), job("e2e", 11, 30, "unit")
	lint.Gate = "" // never gated
	pr := PullRequest{Number: 7, Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{lint, unit, e2e}}}}
	cases := []struct {
		name    string
		skips   map[string]bool
		wait    time.Duration
		minutes int
	}{
		// Nothing skipped: the gate delays the gated jobs by its own minute.
		{"nothing", nil, 31 * time.Minute, 2 + 10 + 19 + 1},
		// Skipping the short side of a chain shortens it by that side only,
		// keeping the minute e2e queued after unit.
		{"unit", map[string]bool{"unit": true}, 21 * time.Minute, 2 + 19 + 1},
		{"both", map[string]bool{"unit": true, "e2e": true}, 2 * time.Minute, 2 + 1},
	}
	for _, tc := range cases {
		r := SimulatePull(pr, tc.skips, time.Minute)
		if r.Wait != 30*time.Minute || r.Simulated != tc.wait || r.SimMinutes != tc.minutes || r.Minutes != 31 {
			t.Errorf("%s: wait %v -> %v, minutes %d -> %d", tc.name, r.Wait, r.Simulated, r.Minutes, r.SimMinutes)
		}
	}
}

func TestSimulatePullSkippingAShortParallelJobSavesNothing(t *testing.T) {
	long := job("long", 0, 20)
	long.Gate = ""
	pr := PullRequest{Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{long, job("short", 0, 5)}}}}
	r := SimulatePull(pr, map[string]bool{"short": true}, 0)
	if r.Simulated != r.Wait || r.SimMinutes != 20 || !slices.Equal(r.Skipped, []string{"short"}) {
		t.Errorf("%+v", r)
	}
}

func TestMissedFailuresAreClassified(t *testing.T) {
	failing := func(name string) JobRun {
		j := job(name, 0, 1)
		j.Conclusion = "failure"
		return j
	}
	retry := job("flaky", 2, 3)
	retry.Attempt = 2
	pr := PullRequest{
		Number: 3, FailedBase: map[string]bool{"\x00broken": true},
		Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{failing("flaky"), retry, failing("broken"), failing("real"), job("fine", 0, 1)}}},
	}
	skips := map[string]bool{"flaky": true, "broken": true, "real": true, "fine": true}
	got := SimulatePull(pr, skips, 0).MissedChecks
	want := []Missed{{3, "broken", MissedFailingBase}, {3, "flaky", MissedFlaky}, {3, "real", MissedUnexplained}}
	if !slices.Equal(got, want) {
		t.Errorf("missed = %v", got)
	}
}

func TestBacktestSkips(t *testing.T) {
	record := func() *Record {
		r := goodRecord(t)
		return &r
	}
	issues := record()
	issues.Issues = []Issue{{Code: IssueExternalNetwork}}
	records := map[string]*Record{"unit": record(), "net": issues, "deploy": record(), "none": nil}
	// The old commits have no configuration.
	base := edit(func(t Tree) { delete(t, ConfigPath) })
	head := edit(func(t Tree) { delete(t, ConfigPath); t["docs/g.md"] = blob("new") })
	skips := BacktestSkips(records, base, head)
	if !skips["unit"] || skips["net"] || skips["deploy"] || skips["none"] {
		t.Errorf("skips = %v", skips)
	}
	head["src/a.js"] = blob("new")
	if BacktestSkips(records, base, head)["unit"] {
		t.Error("a changed input was skipped")
	}
}

func TestPercentile(t *testing.T) {
	values := []time.Duration{4, 1, 3, 2, 5, 6, 7, 8, 9, 10}
	if Percentile(values, 50) != 5 || Percentile(values, 90) != 9 || Percentile(nil, 50) != 0 || Percentile(values, 100) != 10 {
		t.Errorf("p50 %d p90 %d", Percentile(values, 50), Percentile(values, 90))
	}
}

func TestSimulatePullIgnoresTheIdleTimeBetweenRuns(t *testing.T) {
	later := job("labels", 600, 601)
	pr := PullRequest{Runs: []WorkflowRun{
		{Start: at(0), Jobs: []JobRun{job("unit", 0, 10)}},
		{Start: at(600), Jobs: []JobRun{later}},
	}}
	if r := SimulatePull(pr, nil, 0); r.Wait != 10*time.Minute || r.Simulated != 10*time.Minute {
		t.Errorf("wait %v -> %v", r.Wait, r.Simulated)
	}
}

func TestBacktestBlocker(t *testing.T) {
	r := goodRecord(t)
	empty := r
	empty.Inputs = nil
	for name, got := range map[string]string{
		"deploy": BacktestBlocker("deploy", &r), "none": BacktestBlocker("unit", nil), "empty": BacktestBlocker("unit", &empty),
	} {
		if got == "" {
			t.Errorf("%s: not blocked", name)
		}
	}
	if got := BacktestBlocker("unit", &r); got != "" {
		t.Error(got)
	}
}

func TestAFailureInALaterRunIsStillMissed(t *testing.T) {
	bad := job("unit", 20, 30)
	bad.Conclusion = "failure"
	skips := map[string]bool{"unit": true}
	passed := PullRequest{Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{job("unit", 0, 10)}}}, Reruns: []JobRun{bad}}
	if got := SimulatePull(passed, skips, 0); len(got.MissedChecks) != 1 || got.MissedChecks[0].Class != MissedFlaky || got.Wait != 10*time.Minute {
		t.Errorf("%+v", got)
	}
}

func TestLaterRunsCountOnlyForTheSameWorkflow(t *testing.T) {
	bad := job("unit", 20, 30)
	bad.Conclusion = "failure"
	skips := map[string]bool{"unit": true}
	first := job("unit", 0, 0)
	first.Conclusion = "skipped"
	pr := PullRequest{Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{first}}}, Reruns: []JobRun{bad}}
	if got := SimulatePull(pr, skips, 0); len(got.MissedChecks) != 1 || got.MissedChecks[0].Class != MissedUnexplained || len(got.Skipped) != 0 {
		t.Errorf("skipped first: %+v", got)
	}
	other := job("unit", 0, 10)
	other.Workflow = "b.yml"
	pr = PullRequest{Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{bad}}, {Start: at(0), Jobs: []JobRun{other}}}}
	if got := SimulatePull(pr, skips, 0); len(got.MissedChecks) != 1 || got.MissedChecks[0].Class != MissedUnexplained {
		t.Errorf("two workflows: %+v", got)
	}
}

func TestAMatrixThatOnlyExpandedLaterStillCounts(t *testing.T) {
	collapsed := job("tests", 0, 0)
	collapsed.Conclusion = "skipped"
	expanded := job("tests", 5, 6)
	expanded.Name, expanded.Conclusion = "tests (1)", "failure"
	pr := PullRequest{Runs: []WorkflowRun{{Start: at(0), Jobs: []JobRun{collapsed}}}, Reruns: []JobRun{expanded}}
	got := SimulatePull(pr, map[string]bool{"tests": true}, 0).MissedChecks
	if !slices.Equal(got, []Missed{{0, "tests (1)", MissedUnexplained}}) {
		t.Errorf("missed %v", got)
	}
}
