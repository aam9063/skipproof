package core

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"time"
)

// Reason says why a job runs or is skipped. Reasons are stable.
type Reason string

// Reasons.
const (
	ReasonUnknownState    Reason = "unknown" // the reason of the zero Decision
	ReasonInputsUnchanged Reason = "inputs-unchanged"
	ReasonDefaultBranch   Reason = "default-branch"
	ReasonNotConfigured   Reason = "job-not-configured"
	ReasonSensitiveJob    Reason = "job-never-skipped"
	ReasonNoRecord        Reason = "no-record"
	ReasonRecordInvalid   Reason = "record-invalid"
	ReasonNotReusable     Reason = "not-reusable"
	ReasonExpired         Reason = "record-expired"
	ReasonPlatform        Reason = "platform-changed"
	ReasonEnv             Reason = "environment-changed"
	ReasonInput           Reason = "input-changed"
	ReasonSample          Reason = "verification-sample"
)

// Decision is run or skip. Its zero value is run, and only Evaluate can make a
// skip, from a record that matches.
type Decision struct {
	skip   bool
	reason Reason
	path   string
}

// Run is a decision to run the job.
func Run(reason Reason, path string) Decision { return Decision{reason: reason, path: path} }

// Skips reports whether the job can be skipped.
func (d Decision) Skips() bool { return d.skip }

// Verdict is "run" or "skip".
func (d Decision) Verdict() string {
	if d.skip {
		return "skip"
	}
	return "run"
}

// Reason returns the stable reason code.
func (d Decision) Reason() Reason {
	if d.reason == "" {
		return ReasonUnknownState
	}
	return d.reason
}

// Path is the file, variable or detail that caused the decision, if any.
func (d Decision) Path() string { return d.path }

// Situation is the commit and machine a job would run on.
type Situation struct {
	Job string
	// DefaultBranch is set when the commit is being built for the default
	// branch, where everything runs.
	DefaultBranch bool
	Head          Tree
	Now           time.Time
	Platform      Platform
	Env           []EnvHash
}

// Changed lists the inputs of record that differ in head.
func Changed(record Record, head Tree) []Input {
	index := newIndex(head)
	var changed []Input
	for _, in := range record.Inputs {
		// SAFETY: a state that cannot be computed never matches.
		if state := index.state(Observation{Path: in.Path, Kind: in.Kind}); state == "" || state != in.State {
			changed = append(changed, in)
		}
	}
	return changed
}

// Evaluate decides one job. It skips only when every condition is proven.
func Evaluate(config Config, record *Record, s Situation) Decision {
	if _, ok := config.Jobs[s.Job]; !ok {
		return Run(ReasonNotConfigured, "")
	}
	// SAFETY: the default branch always runs everything.
	if s.DefaultBranch {
		return Run(ReasonDefaultBranch, "")
	}
	// SAFETY: deploy, release and security jobs always run.
	if sensitive.MatchString(s.Job) {
		return Run(ReasonSensitiveJob, "")
	}
	switch {
	case record == nil:
		return Run(ReasonNoRecord, "")
	case record.SchemaVersion != SchemaVersion || record.Job != s.Job:
		return Run(ReasonRecordInvalid, "")
	case len(record.Issues) > 0:
		return Run(ReasonNotReusable, record.Issues[0].Code+" "+record.Issues[0].Detail)
	case len(record.Inputs) == 0:
		return Run(ReasonRecordInvalid, "no inputs")
	}
	age := s.Now.Sub(record.CreatedAt)
	if age < 0 || age > time.Duration(config.RecordTTLDays)*24*time.Hour {
		return Run(ReasonExpired, "")
	}
	if s.Platform.Image == "" || record.Platform != s.Platform {
		return Run(ReasonPlatform, s.Platform.OS+"/"+s.Platform.Arch+" "+s.Platform.Image)
	}
	for _, name := range config.Jobs[s.Job].Env {
		was, recorded := envHash(record.Env, name)
		is, present := envHash(s.Env, name)
		if !recorded || !present || was != is {
			return Run(ReasonEnv, name)
		}
	}
	if changed := Changed(*record, s.Head); len(changed) > 0 {
		return Run(ReasonInput, changed[0].Path)
	}
	return Decision{skip: true, reason: ReasonInputsUnchanged}
}

func envHash(env []EnvHash, name string) (string, bool) {
	i := slices.IndexFunc(env, func(e EnvHash) bool { return e.Name == name })
	if i < 0 {
		return "", false
	}
	return env[i].Hash, true
}

// Sample makes a percentage of skips run anyway, chosen by commit and job, so
// that a wrong skip can be caught.
func Sample(d Decision, percent int, commit, job string) Decision {
	if !d.skip {
		return d
	}
	sum := sha256.Sum256([]byte(commit + "\x00" + job))
	if binary.BigEndian.Uint64(sum[:8])%100 < uint64(max(percent, 0)) {
		return Run(ReasonSample, "")
	}
	return d
}
