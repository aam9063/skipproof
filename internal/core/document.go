package core

// Document is what one traced command observed.
type Document struct {
	SchemaVersion int           `json:"schema_version"`
	Job           string        `json:"job"`
	Commit        string        `json:"commit"`
	Setup         bool          `json:"setup"`
	Env           []EnvHash     `json:"env"`
	ExitCode      int           `json:"exit_code"`
	Observations  []Observation `json:"observations"`
	Produced      []string      `json:"produced"`
	Issues        []Issue       `json:"issues"`
}

// network issues are expected while installing dependencies.
var networkIssues = map[string]bool{
	IssueExternalNetwork: true, IssueLocalService: true, IssueUnixSocket: true,
}

// SetupIssues drops the issues that a step declared as setup may have.
func SetupIssues(issues []Issue) []Issue {
	kept := []Issue{}
	for _, i := range issues {
		if !networkIssues[i.Code] {
			kept = append(kept, i)
		}
	}
	return kept
}
