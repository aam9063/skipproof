// Package doctor checks that the environment can run skipproof.
package doctor

import (
	"context"

	"github.com/aam9063/skipproof/internal/core"
)

// Tool is an external program skipproof depends on.
type Tool string

// The external programs that are checked.
const (
	Git    Tool = "git"
	Strace Tool = "strace"
)

// Environment is what doctor needs to observe about the machine.
type Environment interface {
	OS() string
	ToolVersion(ctx context.Context, tool Tool) (string, error)
	InWorkTree(ctx context.Context) (bool, error)
}

// Status is the outcome of one check.
type Status string

// Check outcomes. Only StatusFail makes the report unhealthy.
const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

// Check is the result of one environment check.
type Check struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
}

// Report is the result of all checks.
type Report struct {
	SchemaVersion int     `json:"schema_version"`
	OK            bool    `json:"ok"`
	Checks        []Check `json:"checks"`
}

// Diagnose runs every check against env.
func Diagnose(ctx context.Context, env Environment) Report {
	checks := []Check{
		checkOS(env),
		checkTool(ctx, env, Git, StatusFail),
		checkTool(ctx, env, Strace, straceSeverity(env)),
		checkWorkTree(ctx, env),
	}
	report := Report{SchemaVersion: core.SchemaVersion, OK: true, Checks: checks}
	for _, c := range checks {
		if c.Status == StatusFail {
			report.OK = false
		}
	}
	return report
}

func checkOS(env Environment) Check {
	if env.OS() == "linux" {
		return Check{Name: "os", Status: StatusOK, Detail: "linux"}
	}
	return Check{Name: "os", Status: StatusWarn, Detail: env.OS() + ": tracing needs Linux"}
}

func straceSeverity(env Environment) Status {
	if env.OS() == "linux" {
		return StatusFail
	}
	return StatusWarn
}

func checkTool(ctx context.Context, env Environment, tool Tool, missing Status) Check {
	version, err := env.ToolVersion(ctx, tool)
	if err != nil {
		return Check{Name: string(tool), Status: missing, Detail: err.Error()}
	}
	return Check{Name: string(tool), Status: StatusOK, Detail: version}
}

func checkWorkTree(ctx context.Context, env Environment) Check {
	const name = "work-tree"
	inside, err := env.InWorkTree(ctx)
	switch {
	case err != nil:
		return Check{Name: name, Status: StatusFail, Detail: err.Error()}
	case !inside:
		return Check{Name: name, Status: StatusFail, Detail: "not inside a git work tree"}
	default:
		return Check{Name: name, Status: StatusOK, Detail: "inside a git work tree"}
	}
}
