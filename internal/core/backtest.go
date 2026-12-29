package core

import (
	"slices"
	"strings"
	"time"
)

// Failure classes of a job that would have been skipped but failed.
const (
	MissedFlaky       = "probably-flaky"  // passed when run again on the same commit
	MissedFailingBase = "failing-on-base" // already failed before the pull request
	MissedUnexplained = "unexplained"
)

// JobRun is one attempt of one job of a past workflow run.
type JobRun struct {
	Key        string   // job identifier in the workflow file
	Name       string   // name GitHub shows, unique per matrix instance
	Needs      []string // keys this job waits for
	Check      string   // configured job that gates it, or ""
	Conclusion string
	Attempt    int
	Start, End time.Time
}

// WorkflowRun is one workflow run of the head commit of a pull request.
type WorkflowRun struct {
	Start time.Time
	Jobs  []JobRun
}

// PullRequest is a merged pull request with the results of its last commit.
type PullRequest struct {
	Number     int
	Base, Head Tree            // Base is the merge base
	FailedBase map[string]bool // job names that failed on the merge base
	Runs       []WorkflowRun
}

// Missed is a failure that skipping would have hidden.
type Missed struct {
	PR    int    `json:"pr"`
	Job   string `json:"job"`
	Class string `json:"class"`
}

// PullResult is the simulation of one pull request.
type PullResult struct {
	Number       int           `json:"number"`
	Wait         time.Duration `json:"wait_ns"`
	Simulated    time.Duration `json:"simulated_wait_ns"`
	Skipped      []string      `json:"skipped"`
	Gated        int           `json:"gated_jobs"`
	Minutes      int           `json:"runner_minutes"`
	SimMinutes   int           `json:"simulated_runner_minutes"`
	MissedChecks []Missed      `json:"missed_failures"`
}

// BacktestSkips returns the configured jobs that would have been skipped. A job
// without a reusable record never is.
func BacktestSkips(records map[string]*Record, base, head Tree) map[string]bool {
	b, h := newIndex(base), newIndex(head)
	skips := map[string]bool{}
	for job, record := range records {
		if record == nil || len(record.Issues) > 0 || len(record.Inputs) == 0 || sensitive.MatchString(job) {
			continue
		}
		skips[job] = !slices.ContainsFunc(record.Inputs, func(in Input) bool {
			// Old commits predate the configuration, and a path missing on
			// both sides did not change between them.
			o := Observation{Path: in.Path, Kind: in.Kind}
			return in.Path != ConfigPath && b.state(o) != h.state(o)
		})
	}
	return skips
}

func failed(conclusion string) bool { return conclusion == "failure" || conclusion == "timed_out" }

// SimulatePull replays a pull request as if the gated jobs had asked first.
// decide is what the deciding job itself costs.
func SimulatePull(pr PullRequest, skips map[string]bool, decide time.Duration) PullResult {
	result := PullResult{Number: pr.Number, Skipped: []string{}, MissedChecks: []Missed{}}
	var start, end, simEnd time.Time
	for _, run := range pr.Runs {
		first, attempts := firstAttempts(run.Jobs)
		if start.IsZero() || run.Start.Before(start) {
			start = run.Start
		}
		finish, simulated := schedule(run.Start, first, skips, decide)
		gated := false
		for i, j := range first {
			end, simEnd = latest(end, finish[i]), latest(simEnd, simulated[i])
			if j.Conclusion == "skipped" {
				continue
			}
			minutes := wholeMinutes(j.End.Sub(j.Start))
			result.Minutes += minutes
			if j.Check != "" {
				gated = true
				result.Gated++
			}
			if j.Check == "" || !skips[j.Check] {
				result.SimMinutes += minutes
				continue
			}
			result.Skipped = append(result.Skipped, j.Name)
			if class := classify(attempts[j.Name], pr.FailedBase[j.Name]); class != "" {
				result.MissedChecks = append(result.MissedChecks, Missed{PR: pr.Number, Job: j.Name, Class: class})
			}
		}
		if gated {
			result.SimMinutes += wholeMinutes(decide)
		}
	}
	if !start.IsZero() {
		result.Wait, result.Simulated = max(end.Sub(start), 0), max(simEnd.Sub(start), 0)
	}
	slices.Sort(result.Skipped)
	return result
}

// firstAttempts keeps the first attempt of each job, which is what the pull
// request waited for, and every attempt for classification.
func firstAttempts(jobs []JobRun) ([]JobRun, map[string][]JobRun) {
	attempts := map[string][]JobRun{}
	for _, j := range jobs {
		attempts[j.Name] = append(attempts[j.Name], j)
	}
	var first []JobRun
	for _, all := range attempts {
		slices.SortFunc(all, func(a, b JobRun) int { return a.Attempt - b.Attempt })
		first = append(first, all[0])
	}
	slices.SortFunc(first, func(a, b JobRun) int { return strings.Compare(a.Name, b.Name) })
	return first, attempts
}

func classify(attempts []JobRun, failedOnBase bool) string {
	at := slices.IndexFunc(attempts, func(j JobRun) bool { return failed(j.Conclusion) })
	switch {
	case at < 0:
		return ""
	case slices.ContainsFunc(attempts[at+1:], func(j JobRun) bool { return j.Conclusion == "success" }):
		return MissedFlaky
	case failedOnBase:
		return MissedFailingBase
	}
	return MissedUnexplained
}

// schedule returns when each job finished and when it would have. Each job keeps
// the queueing delay it had after its dependencies.
func schedule(start time.Time, jobs []JobRun, skips map[string]bool, decide time.Duration) (finish, simulated []time.Time) {
	finish, simulated = make([]time.Time, len(jobs)), make([]time.Time, len(jobs))
	byKey := map[string][]int{}
	for i, j := range jobs {
		byKey[j.Key] = append(byKey[j.Key], i)
	}
	state := make([]int, len(jobs)) // 0 pending, 1 being visited, 2 done
	var visit func(int)
	visit = func(i int) {
		if state[i] != 0 {
			return // done, or a cycle that a valid workflow cannot have
		}
		state[i] = 1
		j := jobs[i]
		ready, simReady := start, start
		for _, key := range j.Needs {
			for _, n := range byKey[key] {
				visit(n)
				ready, simReady = latest(ready, finish[n]), latest(simReady, simulated[n])
			}
		}
		if j.Check != "" {
			simReady = latest(simReady, start.Add(decide))
		}
		switch j.Conclusion {
		case "skipped":
			finish[i], simulated[i] = ready, simReady
		default:
			delay := max(j.Start.Sub(ready), 0)
			finish[i] = latest(ready, j.End)
			if j.Check != "" && skips[j.Check] {
				simulated[i] = simReady
			} else {
				simulated[i] = simReady.Add(delay + max(j.End.Sub(j.Start), 0))
			}
		}
		state[i] = 2
	}
	for i := range jobs {
		visit(i)
	}
	return finish, simulated
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// wholeMinutes is how GitHub bills a job.
func wholeMinutes(d time.Duration) int {
	return int((max(d, 0) + time.Minute - 1) / time.Minute)
}

// Percentile returns the nearest-rank percentile p (1 to 100) of values.
func Percentile(values []time.Duration, p int) time.Duration {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(values))
	rank := (p*len(sorted) + 99) / 100
	return sorted[min(max(rank, 1), len(sorted))-1]
}
