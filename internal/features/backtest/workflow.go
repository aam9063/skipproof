package backtest

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// workflowJob is what a workflow file says about one job.
type workflowJob struct {
	name  string // as GitHub shows it
	open  bool   // the name goes on with the value of an expression
	needs []string
}

// parseWorkflow reads the jobs of a workflow file and what each waits for.
func parseWorkflow(data []byte) (map[string]workflowJob, error) {
	var file struct {
		Jobs map[string]struct {
			Name  string    `yaml:"name"`
			Needs yaml.Node `yaml:"needs"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse workflow: %w", err)
	}
	jobs := map[string]workflowJob{}
	for id, j := range file.Jobs {
		job := workflowJob{name: id}
		// A name built from expressions is only known up to the first one.
		if literal, _, dynamic := strings.Cut(j.Name, "${{"); j.Name != "" && (!dynamic || strings.TrimSpace(literal) != "") {
			job.name, job.open = strings.TrimRight(literal, " (-/"), dynamic
		}
		switch j.Needs.Kind {
		case yaml.ScalarNode:
			job.needs = []string{j.Needs.Value}
		case yaml.SequenceNode:
			if err := j.Needs.Decode(&job.needs); err != nil {
				return nil, fmt.Errorf("parse needs of %s: %w", id, err)
			}
		}
		jobs[id] = job
	}
	return jobs, nil
}

// named reports whether shown is the job called name, one of its matrix
// instances or a job of the workflow it calls.
func named(shown, name string) bool {
	return shown == name || strings.HasPrefix(shown, name+" (") || strings.HasPrefix(shown, name+" / ")
}

func (j workflowJob) claims(shown string) bool {
	if j.open {
		return strings.HasPrefix(shown, j.name)
	}
	return named(shown, j.name)
}

// identify finds the workflow job a shown name belongs to.
func identify(jobs map[string]workflowJob, shown string) (id string, needs []string, found bool) {
	best := ""
	for candidate, j := range jobs {
		// The longest name wins, so that "test" does not claim "test (lint)".
		if j.claims(shown) && (best == "" || len(j.name) > len(jobs[best].name) ||
			len(j.name) == len(jobs[best].name) && candidate < best) {
			best = candidate
		}
	}
	if best == "" {
		return shown, nil, false
	}
	return best, jobs[best].needs, true
}

func hasNeeds(jobs map[string]workflowJob) bool {
	for _, j := range jobs {
		if len(j.needs) > 0 {
			return true
		}
	}
	return false
}
