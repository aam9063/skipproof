# M2: decision

Size: large. Branch: `feat/m2-decision`, stacked on `feat/m1-reliable-tracing` while its review is pending.

## Specs

- **S1** `internal/core` has a `Decision` whose zero value is `Run`. Only evaluating a matching record can produce a skip. Every decision has a stable reason code and, when one caused it, a path.
- **S2** `skipproof record --job <id>` turns the observation documents of a green job on the default branch into a record with the state of each input.
- **S3** `skipproof decide --head <sha> [--json] [--github-output <file>]` returns `run` or `skip` per configured job. Exit 0 decided, 2 usage, 3 internal error.
- **S4** `skipproof explain <job>` lists why the job runs or is skipped and every input that changed.
- **S5** Property tests: no change to a recorded input can produce a skip.
- **S6** Every rule of `BRIEF.md` section 7 (1 to 10) has a test that fails without it; `make test-soundness` runs them.
- **S7** `decide` takes under 2 s on a repository with 50,000 files.

## Tasks

- [x] T1 (S1, S5): record, decision and configuration in `internal/core`.
- [x] T2 (S2, S3, S4): `record`, `decide`, `explain`.
- [x] T3 (S6, S7): soundness suite, rule mutation check, benchmark.

## Log

- **L1** Original request, verbatim: "no pares hasta terminar el proyecto" (session goal). RDD consent is not covered by it.
- **L2** 2026-12-29. The configuration is `.skipproof.json`: the standard library has no YAML parser and a new dependency is not justified for it.
- **L3** 2026-12-29. Rule 3 also needs to know that every step was traced: each configured job declares `traced_steps`, and fewer documents than that means no record.
- **L4** 2026-12-29. RDD consent granted by the owner ("Te autorizo rdd"); applied to the reviews of this project. Release and Marketplace remain out.
- **L5** 2026-12-29. Two gaps the section 7 rules do not name are closed by requiring more: a tracked file changed by an untraced step (`modified-input`), and declared variables that differ between steps and the record (`environment-differs-between-steps`). A runner that does not name its image is non-reusable.
- **L6** 2026-12-29. Decide skips only on `pull_request` and `merge_group` in CI; every other event runs everything.
- **L7** 2026-12-29. M1 review warnings fixed after failing tests: reads under a renamed directory later replaced by a file (possible wrong skip), job control when stdin is redirected in a terminal, missing git error text, unused writer, gosec exclusion narrowed.
- **L8** 2026-12-29. S6: rules 1 to 10 each have tests named after them in `internal/core/decide_test.go`, plus end-to-end cases in `e2e/soundness_test.go`; rules 5 and 8 also rest on the M1 reducer, parser and runner tests. S7: 237 ms. `make check`, `make e2e`, `make test-soundness` pass.
- **L9** 2026-12-29. RDD on M2 (`review-99ad5b985503a507`) found CRITICAL wrong skips that tests had missed: a record committed by the pull request was trusted; a local action used by another local action outside `.github` was not an input. Also: a failed trace blocked every later record; `decide --base` was silently ignored. All fixed after failing tests, with the warnings on broken configuration, trailing or negative configuration values, modified files and lookup cost.
- **L10** 2026-12-29. Known limit: in a terminal session with redirected input, a signal sent only to `skipproof` does not reach the command.
- **L11** 2026-12-29. Second round (`review-9f1bf056b38a6623`): CRITICAL, an explicit `record_ttl_days: 0` became 7; CRITICAL wrong skip, an untracked file read and then removed was ignored. Fixed after failing tests, with: submodules under `.github` breaking `record`, record paths reached through a link, `explain` disagreeing with `decide` in shadow mode, and two misleading names. Reason `default-branch` is now `event-never-reuses`.
