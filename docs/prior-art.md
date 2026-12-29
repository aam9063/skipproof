# Prior art

Accessed 2026-12-29. This records what was read, and what was not.

Tracing a command with `strace` and skipping it when its inputs are unchanged
already exists. skipproof does not claim it as new.

## Conclusion

No tool found offers **both** a backtest over past pull requests with their real
job results **and** job-level skipping. This comes from a limited search; it
cannot prove that none exists.

Claims skipproof must not make:

- That replaying history to estimate savings and missed failures is new.
  Develocity has a simulator for test selection and DiffCI publishes replay
  studies.
- That tracing directory listings and missing files is new. Click CI and Vite
  Task both do it.

## Tools

### Click CI

[repo](https://github.com/grapefruit0205/click/tree/main/ci),
[PR 159](https://github.com/grapefruit0205/click/pull/159). MIT.

- Records under `strace` on the default branch, skips the **step** on a pull
  request when recorded inputs and an environment fingerprint are unchanged.
  Has a `shadow` mode.
- Separates content reads, missing-file lookups and directory listings.
- Always runs on non-loopback or DNS connections, local sockets it did not
  bind, leftover processes, `ptrace` and setuid executables.
- Backtest: replays the files changed by the last 20 `main` commits on its own
  suite. Its authors say those figures do not predict savings elsewhere. No
  replay of past CI results.
- Stated cost: tracing makes file-heavy commands two to four times slower.
- Read: PR description, README, `ci/README`, `ci/click_ci.py`. Not read: the
  input-record and syscall-trace modules under `hooks/`.

### besmiralia/skiptrace

[repo](https://github.com/besmiralia/skiptrace). MIT.

- Go CLI and Action. Skips tests (per package, file or project depending on the
  runner) or a whole command.
- No backtest described. Directory listings and missing files are not described
  in the README.
- Read: README, `action.yml`. Not read: the Go sources.

### thulite-ai/skiptrace

[repo](https://github.com/thulite-ai/skiptrace). MIT or Apache-2.0.

- Rust auditor for path filters against `strace` observations. It does not skip:
  "Observations never authorize skipping a job."
- Records failed lookups. Replays saved observations against candidate filter
  rules, not against CI results.
- Read: README, `action.yml`. Not read: the Rust sources.

### Vite Task (Vite+)

[automatic data tracking](https://github.com/voidzero-dev/vite-plus/blob/main/docs/guide/automatic-data-tracking.md),
[caching](https://github.com/voidzero-dev/vite-plus/blob/main/docs/guide/cache.md). MIT.

- Task-level cache inside `vp run`. Automatically tracks files read,
  missing-file probes, directory listings and written outputs.
- Reuse across CI runs is documented as experimental.
- No backtest described in the pages read.
- Read: the two guides above, from the source repository. `viteplus.dev` itself
  was not reachable.

### DiffCI

[DiffCI/core](https://github.com/DiffCI/core). MIT CLI.

- Selects test files from a static dependency graph with conservative fallback.
- Publishes replay studies with misses, for example "1 of 142 skip decisions
  missed a failing test" on its authors' own repositories.
- Does not skip jobs: "This release does not execute, skip or cancel CI jobs."
- Read: README and commit log. `diffci.com` itself was not reachable.

### Develocity Predictive Test Selection

[user manual](https://docs.develocity.ai/2026.3/using-develocity/predictive-test-selection/).
Commercial.

- Test-level selection. A simulator replays historical build data to estimate
  savings and missed failures before enabling it.
- Read: **search result excerpts only**. The site was not reachable, so verify
  before quoting it publicly.

### Others

- [supersonic-ci](https://github.com/stickerdaniel/supersonic-ci): skips jobs by
  a hash of inputs declared by hand. No backtest.
- [skip-duplicate-actions](https://github.com/fkirc/skip-duplicate-actions):
  duplicate and hand-written path skipping. No backtest.

Not checked: Datadog Test Impact Analysis, CloudBees Smart Tests.

## What is left for skipproof

The combination: evidence from your own past pull requests first, reported as
pipeline wait and not only runner minutes, then job-level skipping decided
before the job starts, with the file that caused each decision, for any language.

## Name

| Place | Check on 2026-12-29 | Result |
|---|---|---|
| npm | `registry.npmjs.org/skipproof` | 404, free |
| PyPI | `pypi.org/pypi/skipproof/json` | 404, free |
| GitHub Marketplace | search and `/marketplace/actions/skipproof` | 0 results, 404 |
| GitHub repositories | repository search by name | only `aam9063/skipproof` |

Trademarks were not checked.
