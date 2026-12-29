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

- [ ] T1 (S1, S5): record, decision and configuration in `internal/core`.
- [ ] T2 (S2, S3, S4): `record`, `decide`, `explain`.
- [ ] T3 (S6, S7): soundness suite, rule mutation check, benchmark.

## Log

- **L1** Original request, verbatim: "no pares hasta terminar el proyecto" (session goal). RDD consent is not covered by it.
- **L2** 2026-12-29. The configuration is `.skipproof.json`: the standard library has no YAML parser and a new dependency is not justified for it.
- **L3** 2026-12-29. Rule 3 also needs to know that every step was traced: each configured job declares `traced_steps`, and fewer documents than that means no record.
