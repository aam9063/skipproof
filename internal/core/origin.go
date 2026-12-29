package core

// Origin is where a run happened.
type Origin struct {
	CI     bool   // running in GitHub Actions
	Event  string // workflow event, when CI
	Ref    string // full git ref, when CI
	Branch string // checked out branch, otherwise
}

// trustedEvents run the code of the branch they name, written by people who can
// push to it.
var trustedEvents = map[string]bool{"push": true, "schedule": true, "workflow_dispatch": true}

// CanRecord reports whether a run may create records that others will use.
func CanRecord(o Origin, defaultBranch string) bool {
	if defaultBranch == "" {
		return false
	}
	if o.CI {
		return trustedEvents[o.Event] && o.Ref == "refs/heads/"+defaultBranch
	}
	return o.Branch == defaultBranch
}

// reusingEvents are the only workflow events in which a job may be skipped.
var reusingEvents = map[string]bool{"pull_request": true, "merge_group": true}

// RunsEverything reports a run in which nothing may be skipped.
func RunsEverything(o Origin) bool { return o.CI && !reusingEvents[o.Event] }
