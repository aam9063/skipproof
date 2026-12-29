# M1: reliable tracing

Size: large. Branch: `feat/m1-reliable-tracing` from `dev`.

## Specs

- **S1** `skipproof trace --job <id> [--json] [--keep-raw] [--out <dir>] -- <cmd>` runs the command under `strace`, exits with the command's exit code (128+n when killed by signal n) and writes one observation document with `schema_version`.
- **S2** Observations are `content`, `exists`, `listing` and `absent`, with paths relative to the git work tree. Paths outside the work tree are not recorded.
- **S3** Mandatory cases: subprocesses, descriptor-relative paths, symlinks, renames, files created then read, absences, listings, exit codes and signals.
- **S4** Issues make a job non-reusable, each with a stable code: non-loopback network, a local port or Unix socket the job did not open, `io_uring` in use, `ptrace`, a renamed pre-existing directory, a file-handle open, an unhandled or unparsed trace line, an incomplete trace.
- **S5** A pure comparison in `internal/core` reports every recorded input that differs between two git trees. An untracked input is always reported.
- **S6** For the Node, Python and Go fixtures, changing any recorded input makes the comparison report it, and an unrelated content edit does not.
- **S7** Tracing uses cold tool caches (`GOCACHE`, `PYTHONDONTWRITEBYTECODE`).
- **S8** Tracing overhead is measured and documented per fixture.

## Tasks

- [x] T1 (S2, S3, S4, S5): observation types, event reduction and tree comparison in `internal/core`.
- [x] T2 (S3, S4): `strace` output parser in `internal/platform/strace`.
- [x] T3 (S1, S7): runner, `trace` command and git trees.
- [x] T4 (S6, S8): fixtures, `make fixtures`, end-to-end tests, overhead.

## Log

- **L1** Original request, verbatim: "Ok" (approving the two changes to `BRIEF.md` section 7 proposed at the end of M0: untracked files only inside the work tree; local ports the job did not open are non-reusable), so that M1 starts with them.
- **L2** 2026-12-29. Probe: `strace` 6.8 with `-y` annotates `AT_FDCWD` and descriptors with resolved paths; legacy calls such as `access` carry no directory, so the working directory is tracked per process.
- **L3** 2026-12-29. Probe: Node 22 calls `io_uring_setup` on its own. Decision: inject `ENOSYS` so programs fall back to traced system calls, instead of marking every Node job non-reusable.
- **L4** 2026-12-29. The M1 exit criterion says the decision flips to `run`. The `Decision` type needs a record, which is M2, so M1 proves it with the comparison in S5.
- **L5** 2026-12-29. Known limits, to close before `enforce`: a command that leaves background processes running keeps `strace` waiting; a shebang interpreter is opened by the kernel and is not observed; setuid programs lose privileges under tracing.
- **L6** 2026-12-29. T1 and T2: RED seen (undefined symbols for core, failing cases for later fixes). The `trace` command's tests were written together with its code, without a RED run.
- **L7** 2026-12-29. Real fixtures found three defects, each fixed after a failing test: signal calls and the `???` line marked Go jobs non-reusable; a lookup of an empty path was recorded as an absent repository root.
- **L8** 2026-12-29. Code reading found a possible wrong skip: a renamed tracked directory removed later in the run lost its reads. It now counts as `renamed-directory` unless the destination is proven to be a file.
- **L9** 2026-12-29. T4: `make e2e` passes. For the three fixtures every recorded input, changed, is reported by the comparison and an unrelated edit is not. Inputs inside `.git` and the root's existence cannot be changed and are skipped by the test.
- **L10** 2026-12-29. S8: overhead +35 % (Node), +131 % (Python), +37 % (Go), above the 30 % budget. Cause and method in `docs/performance.md`.
- **L11** 2026-12-29. RDD consent granted by the owner in chat ("Te autorizo rdd"). Lineage `review-8a640f9bcf9e5226`, high risk, four lenses, correction required.
- **L12** 2026-12-29. Fixed after failing tests: signals to `skipproof` were swallowed with `/dev/null` as stdin (CRITICAL); a command strace could not run returned 1 instead of 3; a `stat` result ignored a size change, a possible wrong skip; relative unix socket names were shared between directories; a tracked path seen absent reported `untracked-input`. Also fixed: scratch cleanup replacing the command's result, a stale doc comment.
- **L13** 2026-12-29. Existence inputs now compare type, mode and size. `BRIEF.md` section 6 says "existence and type"; this is stricter and can only turn a skip into a run.
- **L14** 2026-12-29. Deferred: the whole trace is held in memory (measure on real repositories in M3); the unused `stdout` parameter of `trace.Run`; gosec is off for all of `e2e/`.
- **L15** 2026-12-29. Second review round (`review-1d7da67db56f8c57`) found two more wrong skips, both fixed after failing tests: a listed or looked-into submodule that moved, and an absent path reached through a new link. Also fixed: signals captured in terminal runs and during parsing, a missing log counted as a started command, comments and two missing tests.
- **L16** 2026-12-29. Open limit: `SIGKILL` of `skipproof` can leave the traced command running (needs `strace --kill-on-exit`, newer than the runner images guarantee).
- **L17** 2026-12-29. The targeted validator rejected the second correction (VAL-001): interactive runs no longer survived Ctrl-C. Lineage `review-1d7da67db56f8c57` is escalated. Fixed: terminal signals are absorbed again and only SIGTERM keeps its default.
