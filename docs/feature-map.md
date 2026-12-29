# Feature map

Maps a report to a command, a code location and a way to reproduce it. Update it
in the same PR that adds, renames or removes a command, flag, output field or
Action input.

`doctor`, `trace`, `record`, `decide` and `explain` exist today. Entries marked *planned* describe the contract in
`BRIEF.md`; their code does not exist yet.

## Doctor

- What it is: says whether this machine and directory can run skipproof
- Sub-features: OS, git, strace and git work tree checks
- How to reach it: `skipproof doctor [--json]`
- Exit codes: 0 healthy (warnings allowed), 1 a check failed, 2 usage error, 3 could not write the report
- JSON: `schema_version`, `ok`, `checks[].name|status|detail`
- Code location: `internal/features/doctor/` (canonical feature to copy), `internal/platform/system.go`
- External systems: git, strace
- Fixtures and tests: `internal/features/doctor/doctor_test.go`, `e2e/doctor_test.go`
- Known pitfalls: a missing strace fails only on Linux, because `decide`, `explain` and `backtest` do not trace

## Trace

- What it is: runs a command under strace, keeps its exit code and saves what it read, listed or looked for
- Sub-features: inputs (`content`, `exists`, `listing`, `absent`), reasons that make a job non-reusable, raw log
- How to reach it: `skipproof trace --job <id> [--json] [--keep-raw] [--out <dir>] -- <cmd>`
- Exit codes: the command's own (128+n for signal n); 2 usage error, 3 the command was not run
- Output: `<out>/<job>/<time>.json` with `schema_version`, `job`, `exit_code`, `observations[].path|kind`, `issues[].code|detail`. Default `<out>`: `$RUNNER_TEMP/skipproof`, else `.skipproof/observations`. `--json` prints the summary to stderr, because stdout belongs to the command
- Code location: `internal/features/trace/`, `internal/platform/strace/` (runner and parser), `internal/core/reduce.go` (events to inputs), `internal/core/tree.go` (comparison)
- External systems: strace, git
- Fixtures and tests: `testdata/repos/`, `make fixtures`, `e2e/trace_test.go`
- Known pitfalls: a command that leaves background processes keeps `strace` waiting; a shebang interpreter is opened by the kernel and not observed; setuid programs (`sudo`) lose privileges; `io_uring` is refused so programs fall back to traced calls

## Record

- What it is: turns the observations of a green job into a record with the state of each input
- How to reach it: `skipproof record --job <id> [--in <dir>] [--records <dir>] [--json]`, after `trace`, on the default branch
- Exit codes: 0 recorded, 1 not recorded (job failed, other branch, job not configured), 2 usage, 3 internal
- Output: `<records>/<job>.json`, default `.skipproof/records`. A record with `issues` replaces an older one and never skips
- Code location: `internal/features/record/`, `internal/core/record.go`
- Fixtures and tests: `internal/core/decide_test.go`, `e2e/soundness_test.go`
- Known pitfalls: a failed step removes the old record; declared variables must be the same in every step and in the record step

## Decide

- What it is: says whether each configured job can be skipped, and why
- How to reach it: `skipproof decide [--head <sha>] [--base <sha>] [--records <dir>] [--json] [--github-output <file>] [--summary <file>]`
- Exit codes: 0 decided, 2 usage error, 3 internal error (callers must treat it as run)
- Output: `jobs[].decision|would_skip|reason|path`; `--github-output` appends `skip=["job"]`, empty in shadow mode
- Configuration: `.skipproof.json` in the evaluated commit: `schema_version`, `default_branch`, `mode`, `record_ttl_days`, `sample_percent`, `jobs.<id>.traced_steps|env|dependencies`
- Code location: `internal/features/decide/`, `internal/core/decide.go`, `internal/core/snapshot.go`
- Fixtures and tests: `e2e/soundness_test.go`, `make test-soundness`
- Known pitfalls: evaluate the merge commit on `pull_request` events; outside `pull_request` and `merge_group` nothing is skipped in CI

## Explain

- What it is: shows why a job runs or is skipped and which recorded inputs changed
- How to reach it: `skipproof explain <job> [--head <sha>] [--records <dir>] [--json]`
- Code location: `internal/features/explain/`
- Known pitfalls: run it with the same environment as `decide`, or the reason differs

## Backtest

- What it is: replays merged pull requests with today's records and reports the wait time and runner minutes skipping would have saved, and the failures it would have hidden
- Sub-features: missed failure classes (`probably-flaky`, `failing-on-base`, `unexplained`), verdict, cache and resume, rate limit waits
- How to reach it: `skipproof backtest [--prs 50] [--repo owner/name] [--records <dir>] [--cache <dir>] [--refresh] [--decide-cost 30s] [--json] [--markdown <file>] [--html <file>]`
- Exit codes: 0 report produced, 2 usage error, 3 no report (configuration, record or API failure)
- Output: with `--json`, `schema_version`, `before|after.wait_p50_ns|wait_p90_ns|runner_minutes`, `missed_failures[]`, `not_evaluated[]`, `pull_requests[]`
- Configuration: `jobs.<id>.check` is the job name GitHub shows when it differs from `<id>`; matrix instances and called workflows are matched by prefix
- Code location: `internal/features/backtest/`, `internal/core/backtest.go`, `internal/platform/github/`
- External systems: GitHub REST API (`GITHUB_TOKEN`, `GH_TOKEN` or `gh auth token`)
- Fixtures and tests: `internal/features/backtest/command_test.go`, `internal/platform/github/client_test.go`
- What one pull request lacks (404, 422, oversized tree, no merge base, unreadable workflow, a job name that cannot be matched in a workflow that uses `needs`, unfinished or no `pull_request` jobs) leaves it out; any other API failure ends without a report. Run listings are never cached, jobs only once their run finished
- Known pitfalls: a tool that walks the whole tree (`gofmt -l .`) reads `.git` and makes a record non-reusable; so does Go's VCS stamping, avoided with `GOFLAGS=-buildvcs=false`

## Fetch

- What it is: downloads the records that the default branch published
- How to reach it: `skipproof fetch --out <dir> [--repo owner/name] [--workflow ci.yml]` (defaults from `GITHUB_REPOSITORY` and `GITHUB_WORKFLOW_REF`)
- Exit codes: 0 done, including no records yet; 2 usage error; 3 API, configuration or record failure (every job must run)
- Code location: `internal/features/fetch/`, `internal/platform/github/records.go`
- External systems: GitHub Actions artifacts (`actions: read`)
- Known pitfalls: only `push`, `schedule` and `workflow_dispatch` runs of the default branch of this repository are trusted; records older than the artifact retention (8 days) are gone

## GitHub Action

- What it is: `action.yml`, with `command: setup|decide|record|save`. `decide` writes the job summary and one pull request comment and outputs `skip`
- How to reach it: see `.github/workflows/ci.yml`, which runs it on this repository in `shadow`
- Code location: `action.yml`
- Known pitfalls:
  - gate with `!cancelled() && !contains(needs.skipproof.outputs.skip, '"job"')`; a job that only declares `needs: skipproof` is skipped, and reported as Success, when `skipproof` fails
  - trace every step of a gated job that does work, or its record misses inputs; set `traced_steps` when there are several
  - do not gate matrix jobs: one instance's record says nothing about the others
  - the `skipproof` job needs the same values of the declared `env` variables as the job it decides on
  - a build or strace installation failure in `setup` fails the job: retry it
  - the action builds from source with the runner's Go, as no release exists
