# M0: validate the gap and scaffold the project

Size: large. Branch: `chore/m0-validate-and-scaffold` from `dev`.

## Specs

- **S1** `docs/prior-art.md` covers Click CI, besmiralia/skiptrace, thulite-ai/skiptrace, Vite Task and DiffCI from their code or documentation, with links, access date and what was actually read.
- **S2** `docs/prior-art.md` answers whether any tool already offers a backtest over past PRs together with job-level skipping. If one does, work stops and Albert gets alternatives.
- **S3** Name availability for `skipproof` is recorded for npm, PyPI, GitHub and the GitHub Actions Marketplace.
- **S4** A Go module `github.com/aam9063/skipproof` builds `./bin/skipproof` with the layout in `AGENTS.md` section 9. `skipproof doctor [--json]` is the canonical feature to copy.
- **S5** `make check` runs typecheck, lint, test and arch and exits 0 locally.
- **S6** A deliberate violation of each import boundary makes `make check` fail.
- **S7** CI runs `make check` on GitHub Actions with actions pinned to full commit SHAs and least-privilege permissions, and passes.
- **S8** `docs/feature-map.md`, `docs/glossary.md` and `docs/build-log.md` exist.

## Tasks

- [x] T1 (S1, S2, S3): prior art research. Route: direct, web research.
- [x] T2 (S4, S8): Go skeleton, `doctor`, docs. Route: direct, test first.
- [x] T3 (S5, S6): Makefile, lint rules, arch check. Route: direct.
- [x] T4 (S7): CI workflow. Route: direct. Verification needs push access.

## Log

- **L1** Original request, verbatim: "Lee BRIEF.md y AGENTS 2.md completos. El repo es <URL>. Conéctalo siguiendo la sección 1 del brief, comprueba gentle-ai y empieza por M0 con ODD y RDD."
- **L2** 2026-12-29. The `<URL>` placeholder was not filled in. Used `github.com/aam9063/skipproof`, the name given in `BRIEF.md` section 1 and the repository attached to the session.
- **L3** 2026-12-29. Initial commit created on local `main`, `dev` created from it. `git push` returned HTTP 403 ("Claude doesn't have GitHub access to aam9063/skipproof"). Nothing is pushed yet. Branch protection not set.
- **L4** 2026-12-29. gentle-ai 5.4.0 installed with `go install`. `doctor`: engram and gga missing, no install state. `sync --dry-run` only, no sync. RDD on by default.
- **L5** 2026-12-29. Engram is not available, so this document has no mirror (pending).
- **L6** 2026-12-29. T1 done in `docs/prior-art.md`. No tool found with backtest over PRs plus job-level skipping, so the stop criterion does not apply. `viteplus.dev`, `diffci.com` and `docs.develocity.ai` were unreachable.
- **L7** 2026-12-29. Design requirement for M4: a job that only declares `needs: skipproof` is skipped when `skipproof` fails, and a skipped job reports Success even when required ([needs](https://docs.github.com/en/actions/how-tos/write-workflows/choose-what-workflows-do/use-jobs), [conditions](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-jobs-with-conditions)). Every gated job must use `if: ${{ !cancelled() && needs.skipproof.outputs.<job> != 'skip' }}`, and the Action must be tested with a failing `skipproof` job.
- **L8** 2026-12-29. T2: RED with `go test ./...` (build failed, undefined symbols), then GREEN. `make check` exit 0, `make e2e` exit 0, `./bin/skipproof doctor --json` exit 0.
- **L9** 2026-12-29. T3: each violation made `make check` or its step fail: core importing os, net/http, features or platform, reading the clock or exporting `any`; a feature importing a feature or os/exec; cmd importing net/http; `panic`; an unchecked error; a stray `internal/` package. Feature isolation and `any` are enforced by `internal/archtest`, not depguard.
- **L10** 2026-12-29. T4 written. `actionlint` and `zizmor --offline` pass locally. The workflow has never run: S7 is open until push access exists.
- **L11** 2026-12-29. `golangci-lint` pinned to v2.14.0, the version verified here. `make fixtures` (M1) and `make test-soundness` (M2) fail on purpose until implemented.
- **L12** 2026-12-29. Open question for M1: its exit criterion ("changing any recorded input flips the decision to run") needs the M2 decision function. Plan: build the minimal pure comparison in `internal/core` during M1.
- **L13** 2026-12-29. RDD: `review assess --base-ref dev` returned `high` risk, `review_due: true`. `review start` (lineage `review-29eb34d6d0d1d0cb`) returned `consent_required`. Waiting for Albert's answer. Push retried, still 403.
- **L14** 2026-12-29. Access fixed. `main`, `dev` and the M0 branch pushed; PR #1 to `dev` opened. This supersedes L3. Branch protection on `main` is still to be set by hand (the session proxy refuses that API).
- **L15** 2026-12-29. PR #1 CI green on `32ea821` ([run 52590620274](https://github.com/aam9063/skipproof/actions/runs/52590620274)). This closes S7.
- **L16** 2026-12-29. RDD: Albert chose "Review this change". Lineage `review-6b6ed9d9dcdc1303`, four lenses (risk, resilience, readability, reliability) completed, state `approved`, acknowledged. Reviewed boundary: `32ea821`.
- **L17** 2026-12-29. The text of any non-blocking findings was not kept: the acknowledgement removes the stored results and the capture output had been filtered. From now on, save the full output of every `capture-result` before acknowledging.

## Outcome

S1 to S8 hold. T1 to T4 done. Pending: branch protection on `main` (manual). Next: M1, after the safety rule questions in L12 and below.

- Rule 5, untracked files: read literally, every job is non-reusable because runner toolchains are not in git. Proposal: apply it inside the workspace and cover the rest with the runner image in the record key.
- Rule 5, network: a service on `localhost` goes undetected. Proposal: connecting to a local port the job did not open makes it non-reusable.
