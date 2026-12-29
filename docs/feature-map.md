# Feature map

Maps a report to a command, a code location and a way to reproduce it. Update it
in the same PR that adds, renames or removes a command, flag, output field or
Action input.

Only `doctor` exists today. Entries marked *planned* describe the contract in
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

## Trace (planned, M1)

- What it is: runs a command under strace, keeps its exit code and saves what it observed
- How to reach it: `skipproof trace --job <id> -- <cmd>`
- Code location: `internal/features/trace/`

## Record (planned, M2)

- What it is: turns the observations of a green job into a record with input hashes
- How to reach it: `skipproof record`
- Code location: `internal/features/record/`

## Decide (planned, M2)

- What it is: says whether each job can be skipped, and why
- How to reach it: `skipproof decide --base <sha> --head <sha> [--json]`
- Exit codes: 0 decided, 2 usage error, 3 internal error (callers must treat it as run)
- Code location: `internal/features/decide/`
- Known pitfalls: evaluate the merge commit on `pull_request` events, not the branch head

## Explain (planned, M2)

- What it is: shows why a job runs or is skipped and which files trigger it
- How to reach it: `skipproof explain <job>`
- Code location: `internal/features/explain/`

## Backtest (planned, M3)

- What it is: simulates decisions on past pull requests and reports wait time and missed failures
- How to reach it: `skipproof backtest --prs 50`
- Code location: `internal/features/backtest/`

## GitHub Action (planned, M4)

- What it is: runs `decide` before the other jobs, in `shadow` or `enforce` mode
- Code location: `action.yml`
- Known pitfalls: a job that only declares `needs: skipproof` is skipped, and reported as Success, when `skipproof` fails. Gate with `!cancelled() && ... != 'skip'`
