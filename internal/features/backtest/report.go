package backtest

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// worthIt is the drop of the median wait below which skipping does not pay, the
// bar BRIEF.md section 9 sets.
const worthIt = 20

// reportSchema versions the JSON report.
const reportSchema = 1

// JobSummary says whether a configured job's record can ever skip it.
type JobSummary struct {
	Job    string `json:"job"`
	Record string `json:"record"` // "usable", or why the job can never be skipped
}

// Unevaluated is a pull request that could not be replayed.
type Unevaluated struct {
	PR  int    `json:"pr"`
	Why string `json:"why"`
}

// Totals compares what happened with what would have.
type Totals struct {
	P50     time.Duration `json:"wait_p50_ns"`
	P90     time.Duration `json:"wait_p90_ns"`
	Minutes int           `json:"runner_minutes"`
}

// Report is the result of a backtest.
type Report struct {
	SchemaVersion int               `json:"schema_version"`
	Repository    string            `json:"repository"`
	Date          string            `json:"date"`
	DecideCost    time.Duration     `json:"assumed_decide_cost_ns"`
	Jobs          []JobSummary      `json:"jobs"`
	Before        Totals            `json:"before"`
	After         Totals            `json:"after"`
	SkippedJobs   int               `json:"skipped_jobs"`
	GatedJobs     int               `json:"gated_jobs"`
	Missed        []core.Missed     `json:"missed_failures"`
	Unevaluated   []Unevaluated     `json:"not_evaluated"`
	Pulls         []core.PullResult `json:"pull_requests"`
}

func newReport(repository string, now time.Time, decide time.Duration, records map[string]*core.Record) Report {
	r := Report{
		SchemaVersion: reportSchema, Repository: repository, Date: now.UTC().Format(time.DateOnly), DecideCost: decide,
		Jobs: []JobSummary{}, Missed: []core.Missed{}, Unevaluated: []Unevaluated{}, Pulls: []core.PullResult{},
	}
	for _, job := range slices.Sorted(maps.Keys(records)) {
		summary := JobSummary{Job: job, Record: "usable"}
		if why := core.BacktestBlocker(job, records[job]); why != "" {
			summary.Record = why
		}
		r.Jobs = append(r.Jobs, summary)
	}
	return r
}

func (r *Report) add(p core.PullResult) {
	r.Pulls = append(r.Pulls, p)
	r.SkippedJobs += len(p.Skipped)
	r.GatedJobs += p.Gated
	r.Before.Minutes += p.Minutes
	r.After.Minutes += p.SimMinutes
	r.Missed = append(r.Missed, p.MissedChecks...)
}

func (r *Report) finish() {
	var before, after []time.Duration
	for _, p := range r.Pulls {
		before, after = append(before, p.Wait), append(after, p.Simulated)
	}
	r.Before.P50, r.Before.P90 = core.Percentile(before, 50), core.Percentile(before, 90)
	r.After.P50, r.After.P90 = core.Percentile(after, 50), core.Percentile(after, 90)
}

// Verdict says in one sentence whether enabling skips looks worth it.
func (r Report) Verdict() string {
	unexplained := 0
	for _, m := range r.Missed {
		if m.Class == core.MissedUnexplained {
			unexplained++
		}
	}
	switch {
	case len(r.Pulls) == 0:
		return "No pull request could be evaluated, so there is nothing to conclude."
	case unexplained > 0:
		return fmt.Sprintf("Do not enable: %d failure(s) would have been missed with no explanation.", unexplained)
	}
	drop := 0
	if r.Before.P50 > 0 {
		drop = int(100 * (r.Before.P50 - r.After.P50) / r.Before.P50)
	}
	switch {
	case drop < 0:
		return fmt.Sprintf("Not worth it: the median wait would have grown %d%%.", -drop)
	case drop < worthIt:
		return fmt.Sprintf("Probably not worth it: the median wait would have dropped %d%%, under the %d%% bar.", drop, worthIt)
	}
	return fmt.Sprintf("The median wait would have dropped %d%%.", drop)
}

var limits = []string{
	"An estimate, not a guarantee: today's records are used to judge old pull requests.",
	"Only the last commit of each pull request is replayed.",
	"The cost of the deciding job is assumed, not measured; set it with --decide-cost.",
	"Skipped jobs are assumed not to block the jobs that need them.",
}

func clock(d time.Duration) string {
	d = d.Round(time.Second)
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func (r Report) rows() [][2]string {
	arrow := func(a, b string) string { return a + "  ->  " + b }
	return [][2]string{
		{"Pull requests evaluated", fmt.Sprint(len(r.Pulls))},
		{"PR wait (p50)", arrow(clock(r.Before.P50), clock(r.After.P50))},
		{"PR wait (p90)", arrow(clock(r.Before.P90), clock(r.After.P90))},
		{"Runner minutes", arrow(fmt.Sprint(r.Before.Minutes), fmt.Sprint(r.After.Minutes))},
		{"Jobs that would have been skipped", fmt.Sprintf("%d of %d", r.SkippedJobs, r.GatedJobs)},
		{"Failures that would have been missed", fmt.Sprint(len(r.Missed))},
		{"Could not evaluate", fmt.Sprintf("%d PRs", len(r.Unevaluated))},
	}
}

// Markdown renders the report. The terminal shows the same text.
func (r Report) Markdown() string {
	var s strings.Builder
	fmt.Fprintf(&s, "# skipproof backtest: %s\n\n%s\n\n**%s**\n\n| | |\n|---|---|\n", r.Repository, r.Date, r.Verdict())
	for _, row := range r.rows() {
		fmt.Fprintf(&s, "| %s | %s |\n", row[0], row[1])
	}
	section := func(title string, lines []string) {
		if len(lines) > 0 {
			fmt.Fprintf(&s, "\n## %s\n\n- %s\n", title, strings.Join(lines, "\n- "))
		}
	}
	var jobs, missed, unevaluated []string
	for _, j := range r.Jobs {
		jobs = append(jobs, j.Job+": "+j.Record)
	}
	for _, m := range r.Missed {
		missed = append(missed, fmt.Sprintf("PR #%d %s: %s", m.PR, m.Job, m.Class))
	}
	for _, u := range r.Unevaluated {
		unevaluated = append(unevaluated, fmt.Sprintf("PR #%d: %s", u.PR, u.Why))
	}
	section("Jobs", jobs)
	section("Missed failures", missed)
	section("Not evaluated", unevaluated)
	section("Limits", limits)
	return s.String()
}

var page = template.Must(template.New("report").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>skipproof backtest: {{.Report.Repository}}</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem}
table{border-collapse:collapse;width:100%}td,th{border-bottom:1px solid #8884;padding:.4rem;text-align:left}
.verdict{font-weight:600}@media(prefers-color-scheme:dark){body{background:#111;color:#eee}}</style></head><body>
<h1>skipproof backtest</h1><p>{{.Report.Repository}}, {{.Report.Date}}</p><p class="verdict">{{.Report.Verdict}}</p>
<table>{{range .Rows}}<tr><th>{{index . 0}}</th><td>{{index . 1}}</td></tr>{{end}}</table>
<h2>Jobs</h2><ul>{{range .Report.Jobs}}<li>{{.Job}}: {{.Record}}</li>{{end}}</ul>
{{with .Report.Missed}}<h2>Missed failures</h2><ul>{{range .}}<li>PR #{{.PR}} {{.Job}}: {{.Class}}</li>{{end}}</ul>{{end}}
{{with .Report.Unevaluated}}<h2>Not evaluated</h2><ul>{{range .}}<li>PR #{{.PR}}: {{.Why}}</li>{{end}}</ul>{{end}}
<h2>Limits</h2><ul>{{range .Limits}}<li>{{.}}</li>{{end}}</ul></body></html>
`))

func emit(r Report, o options, w Workspace, stdout io.Writer) error {
	// The terminal comes first: a bad file path must not lose the report.
	if o.json {
		if err := json.NewEncoder(stdout).Encode(r); err != nil {
			return err
		}
	} else if _, err := io.WriteString(stdout, r.Markdown()); err != nil {
		return err
	}
	if o.markdown != "" {
		if err := w.Write(o.markdown, []byte(r.Markdown())); err != nil {
			return fmt.Errorf("write %s: %w", o.markdown, err)
		}
	}
	if o.html != "" {
		var s strings.Builder
		if err := page.Execute(&s, struct {
			Report Report
			Rows   [][2]string
			Limits []string
		}{r, r.rows(), limits}); err != nil {
			return fmt.Errorf("render HTML: %w", err)
		}
		if err := w.Write(o.html, []byte(s.String())); err != nil {
			return fmt.Errorf("write %s: %w", o.html, err)
		}
	}
	return nil
}
