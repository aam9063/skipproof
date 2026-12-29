# Build log

## 2026-12-29, M0

- Tracing commands and skipping unchanged ones already exists (`prior-art.md`).
  The angle is evidence first: would it have paid off on your own past PRs?
- Develocity and DiffCI already replay history for test selection, so the
  replay itself is not new either.
- Found while checking the design: a failing `skipproof` job would have made
  dependent required jobs report Success. Gated jobs need an explicit
  condition that runs them when the decision is missing.
