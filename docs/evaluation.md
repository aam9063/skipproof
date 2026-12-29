# M3 evaluation

Measured on 2026-12-29 with `skipproof backtest --prs 50 --repo <repo>`, records traced on Linux from the default branch, and the default assumption of a 30 s deciding job (assumed, not measured).

| Repository | Jobs traced | PRs evaluated | PR wait p50 | Jobs skippable | Missed failures | Why not more |
|---|---|---|---|---|---|---|
| aam9063/skipproof | `make check` | 4 | 1m48s -> 2m18s | 1 of 4 | 0 | the job is shorter than the gain |
| aam9063/Dorsal | `pnpm check` (`e2e` not measured: browsers unavailable) | 32 (4 not) | 2m08s -> 2m38s | 0 of 64 | 0 | nearly every PR changes sources and `docs/feature-map.md`, which the checks read |
| aam9063/trafico-cli | `make check` on Linux, without `govulncheck` | 50 | 2m14s -> 2m14s | 0 of 50 | 0 | a test connects to `127.0.0.1:1` |
| aam9063/Shift-Rescue | `backend`, `frontend` | 22 (3 not) | 0m32s -> 1m02s | 0 of 44 | 0 | tests reach `127.0.0.1:6379`; `oxlint` reads `.git/info/exclude` |

## The bar

`BRIEF.md` section 9 says to stop and present the data if no repository lowers the median wait by 20% or more. **None of these four does.**

The evaluation is **not complete**: it also asks for three public repositories with several jobs. Their Actions history could not be read from the session that ran this, so long pipelines, where skipping has most to gain, are unmeasured.

## What the data says

- The waits here are 32 s to 2 min. A separate deciding job costs about as much as it can save.
- Real jobs were non-reusable for reasons that are correct under the current rules: a refused connection to a local port, `gofmt -l .` and Go's VCS stamping reading `.git`, a vulnerability database on the network.
- Tools that honour ignore files (`ruff`, `oxlint`) read `.git/info/exclude`, which is not tracked.

## Open question for the owner

Should an exclude file with no patterns count as absent? It would change a safety rule, so it has not been done. Measured hypothetically by removing only that reason from the Shift-Rescue `frontend` record: 4 of 44 jobs skippable, median wait unchanged at 1m02s. It does not change the outcome here.

## Reproducing

Write `.skipproof.json` naming each job (`jobs.<id>.check` is the name GitHub shows, `dependencies` the installed directory and its lockfile), commit it, then:

```bash
skipproof trace --job <id> -- <the job's command>
skipproof record --job <id>
skipproof backtest --prs 50 --repo <owner/name>
```
