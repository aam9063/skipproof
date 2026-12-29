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

- [ ] T1 (S2, S3, S4, S5): observation types, event reduction and tree comparison in `internal/core`.
- [ ] T2 (S3, S4): `strace` output parser in `internal/platform/strace`.
- [ ] T3 (S1, S7): runner, `trace` command and git trees.
- [ ] T4 (S6, S8): fixtures, `make fixtures`, end-to-end tests, overhead.

## Log

- **L1** Original request, verbatim: "Ok" (approving the two changes to `BRIEF.md` section 7 proposed at the end of M0: untracked files only inside the work tree; local ports the job did not open are non-reusable), so that M1 starts with them.
- **L2** 2026-12-29. Probe: `strace` 6.8 with `-y` annotates `AT_FDCWD` and descriptors with resolved paths; legacy calls such as `access` carry no directory, so the working directory is tracked per process.
- **L3** 2026-12-29. Probe: Node 22 calls `io_uring_setup` on its own. Decision: inject `ENOSYS` so programs fall back to traced system calls, instead of marking every Node job non-reusable.
- **L4** 2026-12-29. The M1 exit criterion says the decision flips to `run`. The `Decision` type needs a record, which is M2, so M1 proves it with the comparison in S5.
- **L5** 2026-12-29. Known limits, to close before `enforce`: a command that leaves background processes running keeps `strace` waiting; a shebang interpreter is opened by the kernel and is not observed; setuid programs lose privileges under tracing.
