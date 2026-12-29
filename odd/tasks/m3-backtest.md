# M3: backtest

Size: large. Branch: `feat/m3-backtest`.

## Specs

- **S1** `skipproof backtest --prs N` reads merged pull requests from the GitHub API and reports, per job, which would have been skipped.
- **S2** Wait time (p50, p90) comes from job timestamps and `needs`, and includes the cost of the decide job.
- **S3** Every missed failure is classified: probably flaky, failing on the base, or unexplained. Unexplained ones are highlighted.
- **S4** Pagination, rate limits and a local cache: an interrupted run resumes.
- **S5** Terminal, Markdown, JSON and a self-contained HTML. The report states its limits and shows poor results too.
- **S6** Tried on 2 of the owner's repositories and 3 public multi-job ones, without opening issues or pull requests there. Abandonment criteria of `BRIEF.md` section 9 are checked against the data.

## Tasks

- [x] T1 (S1, S2, S3): pure simulation in `internal/core`.
- [x] T2 (S4): GitHub client in `internal/platform`.
- [x] T3 (S1, S5): the `backtest` command.
- [ ] T4 (S6): real repositories.

## Log

- **L1** Original request, verbatim: "no pares hasta terminar el proyecto" (session goal), with "Te autorizo rdd y solo haz terminar el proyecto pero nada de release ni publicar en marketplace".
- **L2** 2026-12-29. Past pull requests are judged with today's records: a job is skippable when no recorded input differs between the merge base and the head. A path missing on both sides counts as unchanged, and `.skipproof.json` is left out, since old commits have neither.
- **L3** 2026-12-29. `go.yaml.in/yaml/v3` is added to read `needs` from workflow files: the standard library has no YAML parser and the wait time cannot be computed without the job graph.
- **L4** 2026-12-29. First real run, on this repository (`make check` as job `check`): 4 pull requests, 1 of 4 jobs skippable, 0 missed, median wait 1m 48s -> 2m 18s with an assumed 30 s decide job. Not worth it on a job this short.
- **L5** 2026-12-29. The first record was not reusable, correctly: `gofmt -l .` and Go's VCS stamping read `.git`, and `golangci-lint` left an `openat` with no path in a dying thread. The first two are fixed in how the job runs; the third in the parser.
- **L6** 2026-12-29. RDD (four lenses): an API failure halfway gave a verdict on a partial sample; unfinished runs were cached; job names with expressions lost their `needs`; plus gate precedence, idle time between runs and missing retries. Fixed with tests. A truncation of the `record` output nobody asked for was reverted.
- **L7** 2026-12-29. RDD second round: a cancelled run hid the finished one and its failures; matrix names built from expressions were not gated; token, cache and message fixes. Fixed with tests.
- **L8** 2026-12-29. `go-basic` still flaked: threads killed at exit leave calls that never return. Lookups and execs whose path strace never read are ignored, read-only opens with a known path count as reads, anything that writes stays flagged. 0 of 60 runs failed afterwards.
- **L9** 2026-12-29. RDD third round (new lineage, the previous correction was over budget): a fail-fast run was discarded with its failures; skipped-then-failed jobs and same names across workflows were misjudged. Fixed with tests. Left open: a 5xx that persists for one pull request ends the backtest, which is the safe side.
- **L10** 2026-12-29. The validator rejected the third correction (an all-skipped workflow dropped its pull request) and escalated that lineage. Fixed with a test; a new review covers the whole change.
- **L11** 2026-12-29. More shapes of the dying-thread calls: known-path lookups count, unnamed opens and timestamp changes are ignored. One run in about 110 of `go-basic` still ends as incomplete-trace ("no exit status"), cause not captured; it resolves to run.
- **L12** 2026-12-29. New review: a matrix that only expanded in a later run hid its failure; failing-on-base ignored a pass on the base; the `gh` token was not bound to the API host. Fixed with tests.
- **L13** 2026-12-29. RDD: approved and acknowledged (lineage review-f30793f31ec20dd5). T4 (real repositories) follows in its own change.
- **L14** 2026-12-29. T4 partly done, see `docs/evaluation.md`: four repositories of the owner, none reaches the 20% bar. Found and fixed: the `statx` probe of Rust tools (PR #7).
- **L15** 2026-12-29. Public repositories not measured: reading their Actions history was not permitted in this session. M3 stays open and, by `BRIEF.md` section 9, the decision to continue goes to Albert. M4 and M5 are not started.
