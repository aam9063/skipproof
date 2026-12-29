// Command skipproof proves which CI jobs can be skipped.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/aam9063/skipproof/internal/features/backtest"
	"github.com/aam9063/skipproof/internal/features/decide"
	"github.com/aam9063/skipproof/internal/features/doctor"
	"github.com/aam9063/skipproof/internal/features/explain"
	"github.com/aam9063/skipproof/internal/features/fetch"
	"github.com/aam9063/skipproof/internal/features/record"
	"github.com/aam9063/skipproof/internal/features/trace"
	"github.com/aam9063/skipproof/internal/platform"
	"github.com/aam9063/skipproof/internal/platform/github"
	"github.com/aam9063/skipproof/internal/platform/strace"
)

const usage = `usage: skipproof <command> [flags]

commands:
  doctor    check the environment
  trace     run a command and record what it reads
  record    save the inputs of a green job
  decide    say which jobs can be skipped
  explain   say why a job runs or is skipped
  backtest  replay past pull requests
  fetch     download the records the default branch published
`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	system := platform.System{}
	observations := ""
	if temp := os.Getenv("RUNNER_TEMP"); temp != "" {
		observations = filepath.Join(temp, "skipproof")
	}
	switch command {
	case "doctor":
		return doctor.Run(ctx, args, system, stdout, stderr)
	case "trace":
		deps := trace.Deps{
			Repo: system, Files: system, Store: system, Now: time.Now(), OutDir: observations, Env: os.LookupEnv,
			Tracer: strace.Runner{Stdin: os.Stdin, Stdout: stdout, Stderr: stderr},
		}
		return trace.Run(ctx, args, deps, stderr)
	case "record":
		deps := record.Deps{Workspace: system, Env: os.LookupEnv, Now: time.Now(), Observations: observations}
		return record.Run(ctx, args, deps, stdout, stderr)
	case "decide":
		deps := decide.Deps{Workspace: system, Env: os.LookupEnv, Now: time.Now()}
		return decide.Run(ctx, args, deps, stdout, stderr)
	case "explain":
		deps := explain.Deps{Workspace: system, Env: os.LookupEnv, Now: time.Now()}
		return explain.Run(ctx, args, deps, stdout, stderr)
	case "fetch":
		open := func(ctx context.Context, repository string) (fetch.Source, error) {
			api := os.Getenv("GITHUB_API_URL")
			client, err := github.New(api, repository, system.GitHubToken(ctx, api), "", false, stderr)
			return github.Published{Client: client}, err
		}
		deps := fetch.Deps{Workspace: system, Env: os.LookupEnv, Open: open}
		return fetch.Command(ctx, args, deps, stdout, stderr)
	case "backtest":
		open := func(ctx context.Context, repository, cacheDir string, refresh bool) (backtest.Source, error) {
			api := os.Getenv("GITHUB_API_URL")
			return github.New(api, repository, system.GitHubToken(ctx, api), cacheDir, refresh, stderr)
		}
		deps := backtest.Deps{Workspace: system, Now: time.Now(), Open: open}
		return backtest.Run(ctx, args, deps, stdout, stderr)
	default:
		// The exit code already reports the failure if stderr is unwritable.
		_, _ = fmt.Fprint(stderr, usage)
		return doctor.ExitUsage
	}
}
