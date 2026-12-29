package core

import (
	"maps"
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
	Workflow   string   // path of the workflow file
	Key        string   // job identifier in the workflow file
	Name       string   // name GitHub shows, unique per matrix instance
	Needs      []string // keys this job waits for
	Gate       string   // identifier of the configured job that gates it, or ""
	Conclusion string
	Attempt    int
	Start, End time.Time
}

// WorkflowRun is one workflow run of the head commit of a pull request.
type WorkflowRun struct {
	Start time.Time
	Jobs  []JobRun
}

// ID tells apart jobs of the same name in different workflows.
func (j JobRun) ID() string { return j.Workflow + "\x00" + j.Name }

// PullRequest is a merged pull request with the results of its last commit.
type PullRequest struct {
	Number     int
	Base, Head Tree            // Base is the merge base
	FailedBase map[string]bool // identities of the jobs that failed on the merge base
	Runs       []WorkflowRun
	// Reruns are jobs of further runs of the head commit. They are not waited
	// for, but what they found still counts.
	Reruns []JobRun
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

// BacktestBlocker returns why a job can never be skipped, or "".
func BacktestBlocker(job string, record *Record) string {
	switch {
	case sensitive.MatchString(job):
		return "its name marks it as never skipped"
	case record == nil:
		return "no record"
	case len(record.Issues) > 0:
		return "not reusable: " + record.Issues[0].Code + " " + record.Issues[0].Detail
	case len(record.Inputs) == 0:
		return "the record has no inputs"
	}
	return ""
}

// BacktestSkips returns the configured jobs that would have been skipped.
func BacktestSkips(records map[string]*Record, base, head Tree) map[string]bool {
	b, h := newIndex(base), newIndex(head)
	skips := map[string]bool{}
	for job, record := range records {
		if BacktestBlocker(job, record) != "" {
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

// Failed reports whether a job conclusion is a failure.
func Failed(conclusion string) bool { return conclusion == "failure" || conclusion == "timed_out" }

// SimulatePull replays a pull request as if the gated jobs had asked first.
// decide is what the deciding job itself costs.
func SimulatePull(pr PullRequest, skips map[string]bool, decide time.Duration) PullResult {
	result := PullResult{Number: pr.Number, Skipped: []string{}, MissedChecks: []Missed{}}
	for _, run := range pr.Runs {
		first, attempts := firstAttempts(run.Jobs)
		for _, j := range pr.Reruns {
			if _, ok := attempts[j.ID()]; ok {
				attempts[j.ID()] = append(attempts[j.ID()], j)
			}
		}
		finish, simulated := schedule(run.Start, first, skips, decide)
		gated := false
		for i, j := range first {
			// Workflows of one push run side by side, so the longest one is
			// the wait. A later run of the same commit adds no idle time.
			result.Wait = max(result.Wait, finish[i].Sub(run.Start))
			result.Simulated = max(result.Simulated, simulated[i].Sub(run.Start))
			// A job skipped at first may have run, and failed, in a later run.
			if j.Gate != "" && skips[j.Gate] {
				if class := classify(attempts[j.ID()], pr.FailedBase[j.ID()]); class != "" {
					result.MissedChecks = append(result.MissedChecks, Missed{PR: pr.Number, Job: j.Name, Class: class})
				}
			}
			if j.Conclusion == "skipped" {
				continue
			}
			minutes := wholeMinutes(j.End.Sub(j.Start))
			result.Minutes += minutes
			if j.Gate != "" {
				gated = true
				result.Gated++
			}
			if j.Gate == "" || !skips[j.Gate] {
				result.SimMinutes += minutes
				continue
			}
			result.Skipped = append(result.Skipped, j.Name)
		}
		if gated {
			result.SimMinutes += wholeMinutes(decide)
		}
	}
	result.MissedChecks = append(result.MissedChecks, missedInReruns(pr, skips)...)
	slices.Sort(result.Skipped)
	return result
}

// missedInReruns finds failures of jobs that no counted run lists by that name:
// a skipped matrix or called workflow only expands in the run that does it.
func missedInReruns(pr PullRequest, skips map[string]bool) []Missed {
	counted := map[string]bool{}
	for _, run := range pr.Runs {
		for _, j := range run.Jobs {
			counted[j.ID()] = true
		}
	}
	_, attempts := firstAttempts(pr.Reruns)
	var missed []Missed
	for _, id := range slices.Sorted(maps.Keys(attempts)) {
		j := attempts[id][0]
		if counted[id] || j.Gate == "" || !skips[j.Gate] {
			continue
		}
		if class := classify(attempts[id], pr.FailedBase[id]); class != "" {
			missed = append(missed, Missed{PR: pr.Number, Job: j.Name, Class: class})
		}
	}
	return missed
}

// firstAttempts keeps the first attempt of each job, which is what the pull
// request waited for, and every attempt for classification.
func firstAttempts(jobs []JobRun) ([]JobRun, map[string][]JobRun) {
	attempts := map[string][]JobRun{}
	for _, j := range jobs {
		attempts[j.ID()] = append(attempts[j.ID()], j)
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
	switch {
	case !slices.ContainsFunc(attempts, func(j JobRun) bool { return Failed(j.Conclusion) }):
		return ""
	case slices.ContainsFunc(attempts, func(j JobRun) bool { return j.Conclusion == "success" }):
		return MissedFlaky // the same commit both passed and failed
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
		if j.Gate != "" {
			simReady = latest(simReady, start.Add(decide))
		}
		switch j.Conclusion {
		case "skipped":
			finish[i], simulated[i] = ready, simReady
		default:
			delay := max(j.Start.Sub(ready), 0)
			finish[i] = latest(ready, j.End)
			if j.Gate != "" && skips[j.Gate] {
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
