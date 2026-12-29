package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
)

// ConfigPath is where a repository declares which jobs may be skipped.
const ConfigPath = ".skipproof.json"

// Modes.
const (
	ModeShadow  = "shadow"
	ModeEnforce = "enforce"
)

// Defaults of the settings a configuration may leave out.
const (
	DefaultRecordTTLDays = 7 // BRIEF.md section 7, rule 7
	DefaultSamplePercent = 5 // of the skips run anyway, rule 10
)

// Dependencies is an untracked directory that a lockfile fully determines.
type Dependencies struct {
	Path     string `json:"path"`
	Lockfile string `json:"lockfile"`
}

// Job is a job that may be skipped.
type Job struct {
	TracedSteps  int            `json:"traced_steps"`
	Check        string         `json:"check"` // job name shown by GitHub, when it differs
	Env          []string       `json:"env"`
	Dependencies []Dependencies `json:"dependencies"`
}

// Config is the content of ConfigPath.
type Config struct {
	SchemaVersion int            `json:"schema_version"`
	DefaultBranch string         `json:"default_branch"`
	Mode          string         `json:"mode"`
	RecordTTLDays *int           `json:"record_ttl_days"`
	SamplePercent *int           `json:"sample_percent"`
	Jobs          map[string]Job `json:"jobs"`
}

// jobName restricts identifiers to what is safe in a file name.
var jobName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// sensitive matches jobs that are never skipped, whatever the configuration says.
var sensitive = regexp.MustCompile(`(?i)(deploy|release|publish|security|codeql|sign)`)

// ValidJobName reports whether name can identify a job.
func ValidJobName(name string) bool { return jobName.MatchString(name) }

// ParseConfig reads a configuration and applies its defaults. Unknown fields are
// rejected, so that a misspelled restriction is never silently ignored.
func ParseConfig(data []byte) (Config, error) {
	var c Config
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("%s: %w", ConfigPath, err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Config{}, errors.New(ConfigPath + ": content after the configuration")
	}
	if c.SchemaVersion != SchemaVersion {
		return Config{}, fmt.Errorf("%s: schema_version must be %d", ConfigPath, SchemaVersion)
	}
	if c.DefaultBranch == "" {
		c.DefaultBranch = "main"
	}
	switch c.Mode {
	case "":
		c.Mode = ModeShadow
	case ModeShadow, ModeEnforce:
	default:
		return Config{}, fmt.Errorf("%s: mode must be %q or %q", ConfigPath, ModeShadow, ModeEnforce)
	}
	if c.RecordTTLDays == nil {
		days := DefaultRecordTTLDays
		c.RecordTTLDays = &days
	}
	if c.SamplePercent == nil {
		percent := DefaultSamplePercent
		c.SamplePercent = &percent
	}
	if *c.RecordTTLDays <= 0 || *c.SamplePercent < 0 || *c.SamplePercent > 100 {
		return Config{}, errors.New(ConfigPath + ": record_ttl_days must be positive and sample_percent between 0 and 100")
	}
	for name, job := range c.Jobs {
		if !ValidJobName(name) {
			return Config{}, fmt.Errorf("%s: invalid job name %q", ConfigPath, name)
		}
		if job.TracedSteps < 0 {
			return Config{}, fmt.Errorf("%s: %s: traced_steps must be positive", ConfigPath, name)
		}
		if job.TracedSteps == 0 {
			job.TracedSteps = 1
			c.Jobs[name] = job
		}
	}
	return c, nil
}

// JobNames returns the configured jobs in a stable order.
func (c Config) JobNames() []string {
	names := make([]string, 0, len(c.Jobs))
	for name := range c.Jobs {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
