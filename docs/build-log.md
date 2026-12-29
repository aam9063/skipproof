# Build log

## 2026-12-29, M0

- Tracing commands and skipping unchanged ones already exists (`prior-art.md`).
  The angle is evidence first: would it have paid off on your own past PRs?
- Develocity and DiffCI already replay history for test selection, so the
  replay itself is not new either.
- Found while checking the design: a failing `skipproof` job would have made
  dependent required jobs report Success. Gated jobs need an explicit
  condition that runs them when the decision is missing.

## 2026-12-29, M1

- Node 22 asks for `io_uring` on its own. Treating that as non-reusable would
  have excluded every Node job, so tracing refuses it instead.
- Running real fixtures found what unit tests did not: Go looks up an empty path
  that was read as "the repository root does not exist".
- `node --test` lists `docs/` and `web/` without reading them, as the brief said.
- Tracing overhead on tiny fixtures: +35 % to +131 % (`performance.md`).

## 2026-12-29, M2 and the M1 review

- Four review rounds on M1 found three wrong skips that tests had missed: a
  `stat` hiding a size change, a moved submodule, and a new symbolic link above
  an absent path. Each became a failing test before its fix.
- Reviewing the fix mattered as much: the second correction broke Ctrl-C and the
  validator rejected it.
- `decide` takes 237 ms on 50,000 files.

## 2026-12-29: first backtests

On four of the owner's repositories no median wait dropped. CI that takes under two or three minutes has nothing to gain from a separate deciding job. See `docs/evaluation.md`.
