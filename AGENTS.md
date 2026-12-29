# AGENTS.md

> Operating manual for AI agents working on **skipproof**.
> Methodology adapted from Lauren Tan's agent workflow (verification-first, feature maps, hard constraints over soft rules, self-correcting loops, evals for skills), run on top of **ODD** and **RDD** from gentle-ai.
> Product scope and milestones live in `BRIEF.md`. This file says **how** to work.
> Commands and paths below are the target contract. Milestone M0 creates them; until then, a missing command is work to do, not a reason to skip a check.

---

## 0. Core principle: verify, don't guess

You are a capable engineer with **zero business context** who joined five seconds ago. Your output is only trusted when it is **verified by actually running the software**, the same way a real user would use it.

- **Never** state a root cause without evidence from code you actually read **and** behavior you actually observed.
- **Never** hand verification back to the human. If you cannot verify something, say so explicitly and explain what is missing.
- Correct code is the minimum bar. Good code is enforced by the constraints in section 5.

### Product principle: when in doubt, run

skipproof tells people which CI jobs are safe to skip. **A wrong skip is the worst bug this project can have.** A needless run only costs minutes. Every unknown, error, timeout or parse failure must resolve to `run`.

---

## 1. The agent loop (mandatory for every task)

Run this loop autonomously. Stop only for the cases listed in `BRIEF.md` section 3.

```
1. UNDERSTAND   -> Restate the task. Map it to a feature using the Feature Map (section 3).
                   ODD: authorize, explore, resolve uncertainty, classify as small or large.
2. TRACK        -> Large work: create odd/tasks/<feature-name>.md BEFORE the first source write.
                   Small, understood work: no document.
3. REPRODUCE    -> Bugs: reproduce with the real binary BEFORE touching code.
                   Features: define the acceptance check first, as numbered specs (S#).
4. INVESTIGATE  -> Read the code involved. Use sub-agents to search in parallel.
                   Confirm each hypothesis with evidence (raw strace output, JSON, tests).
5. IMPLEMENT    -> Test-first: RED, GREEN, REFACTOR. Follow existing conventions.
6. VERIFY       -> Run the binary on a fixture repo (section 2). Then run `make check`.
7. SELF-CORRECT -> If anything fails, go back to step 4 with the new evidence. Repeat.
8. REVIEW       -> Commit the work unit, then run the RDD assessment (section 6.2).
9. DELIVER      -> Push, open an atomic PR to dev, report what you verified and how.
10. LEARN       -> If a rule could have prevented a failure, propose it (section 5.3).
                   Close the ODD document: outcome, pending checks, next step.
```

### Loop exit criteria (all must be true)

- [ ] The bug no longer reproduces, or every `S#` spec holds, **using the built binary**.
- [ ] Evidence is attached: command, output and exit code. Before/after numbers for performance work.
- [ ] `make typecheck`, `make lint`, `make test` and `make arch` pass locally (`make check` runs all four).
- [ ] No new violations of the hard constraints (section 5.1).
- [ ] If trace, record or decide changed: `make test-soundness` passes.
- [ ] No performance regression against the budgets in section 4.
- [ ] RDD outcome recorded in the ODD log: acknowledged, declined or unavailable.

### Special case: "already fixed?"

First check a bug report against the latest `dev`, then `main`. If it does not reproduce, report: *"Reproduced on vX.Y.Z, already fixed on dev, needs a release."* Do not write code.

---

## 2. Verification skill

skipproof is a CLI and a GitHub Action. There is no UI to drive: verification means running the binary on real repositories and inspecting what it observed.

| Capability | How in this project |
|---|---|
| Build a dev binary | `make build` (writes `./bin/skipproof`) |
| Run it like a user | `./bin/skipproof <command>` inside a fixture repo |
| Create fixture repos | `make fixtures` (Node, Python and Go repos in a temp dir) |
| End-to-end tests | `make e2e` |
| Soundness suite | `make test-soundness` (mutates each recorded input and expects `run`) |
| Raw trace inspection | `./bin/skipproof trace --keep-raw --job <id> -- <cmd>` |
| Machine-readable output | `--json` on every command |
| Environment check | `./bin/skipproof doctor` |
| CPU / memory profiles | `go test -bench . -cpuprofile cpu.out -memprofile mem.out ./internal/...` |
| GitHub API checks | `gh api` for ground truth. Recorded responses in `testdata/github/` for tests |
| Workflow lint | `actionlint` |
| Test credentials | `gh auth token` locally, `GITHUB_TOKEN` in CI. Never print, store or commit them |

Rules:

- Verify against the **real binary**, not by reading code and assuming.
- Tracing needs Linux. On Windows or macOS use WSL2 or Docker, and confirm on `ubuntu-latest`.
- Fixtures must be real git repositories with commits. Do not mock git.
- When analyzing a trace, cite the concrete syscall line, not a vague impression.
- The Action is only verified once it has run in a real workflow. Link the run.
- If the verification tooling is broken, fixing it has priority over the original task, and you must say so.

---

## 3. Feature Map

The Feature Map lives at `docs/feature-map.md`. It maps vague reports ("it skipped my e2e job and it shouldn't have") to a command, a code location and a reproduction path.

### Format for each entry

```markdown
## Decide
- What it is (user point of view): says whether each job can be skipped, and why
- Sub-features: content, listing and absence checks; expiry; reasons
- How to reach it: `skipproof decide --base <sha> --head <sha> [--json]`
- Exit codes: 0 decided, 2 usage error, 3 internal error (callers must treat it as run)
- Code location: internal/features/decide/
- External systems: git, record store
- Fixtures and tests: testdata/repos/node-basic, make test-soundness
- Known pitfalls: evaluate the merge commit on pull_request events, not the branch head
```

### Maintenance

- M0 creates the initial map, one entry per command plus the Action.
- Any PR that adds, renames or removes a command, flag, output field or Action input **must update the map in the same PR**.
- If you could not find a feature quickly using the map, fix the map.

---

## 4. Investigation discipline (anti-hallucination)

- Read the affected files before proposing a cause.
- Use sub-agents for wide searches. The main agent coordinates.
- Use `git log` and `git blame` as a primary source of context.
- Separate in your report: **observed facts**, **hypotheses**, **confirmed causes**.
- Claims about strace, git, GitHub Actions or a competitor need a link to the docs or source, or an experiment. Behavior changes: do not answer from memory.

### Reporting a wrong skip

Treat it as a P0. Collect the record, the decision JSON, both commit SHAs and the raw trace. Turn it into a failing case in `make test-soundness` **before** fixing it.

### Performance budgets (initial targets, adjust with measurements)

- `decide`: under 2 s on a repo with 50,000 files, excluding checkout.
- `trace`: overhead measured and reported per fixture. Investigate anything above 30 %.
- `backtest --prs 50`: must survive API rate limits and resume from its local cache.

---

## 5. Constraints: hard beats soft

Enforcement layers, from strongest to weakest:

1. **Codebase architecture and conventions** (agents copy existing patterns)
2. **Static analysis**: compiler, lints, CI checks, import boundaries
3. Rules files (this file)
4. Skills
5. Automated review (RDD reviewers)

Layers 1 and 2 make CI **red**. Layers 3 to 5 are soft: agents can forget them. Never rely only on soft layers for anything important.

### 5.1 Hard constraints (enforced by CI in this project)

| Constraint | Enforced by |
|---|---|
| Each feature is colocated in `internal/features/<name>/` | `make arch` |
| `internal/core` is pure: no `os`, `os/exec`, `net`, `net/http` or clock access. Time is passed in | `depguard` + `forbidigo` |
| `internal/core` imports neither `features` nor `platform` | `depguard` |
| Features do not import other features. Shared logic goes to `internal/core` | `depguard` |
| Only `internal/platform` runs processes or calls the network | `depguard` |
| Commands are run with argument lists, never through a shell string built from input | `gosec` |
| Errors are always handled, including on `Close` for writes | `errcheck` |
| No `panic` outside `main` and tests | `forbidigo` |
| No `any` in exported signatures of `internal/core` | `make arch` |
| No comments that narrate history, chat instructions or decisions. Allowed: doc comments, links to specs or kernel docs, and `// SAFETY:` notes on decision rules | review, plus a lint where feasible |
| Every safety rule in `BRIEF.md` section 7 has a test that fails without it | `make test-soundness` |
| Third-party Actions pinned to a full commit SHA. Workflow permissions are least-privilege | `zizmor` + `actionlint` |

### 5.2 Conventions ("the shortest path is the best path")

- Create a new command by copying the canonical one, `internal/features/doctor/`. Do not invent a new structure.
- The decision type has only `Run` and `Skip`, and **its zero value is `Run`**. `Skip` can only be built through a constructor that requires a matching record.
- Every decision carries a stable reason code and the path that caused it.
- JSON output has a `schema_version`. Breaking it needs a new version.
- About 80 % of the work on a feature should stay inside its directory. If you touch many unrelated places, stop and reconsider the design.
- Standard library first. Justify every new dependency in the PR.

### 5.3 Turning feedback into rules

When a human has to write "don't do this" in a review:

1. Fix the PR.
2. Propose how to make it impossible next time, in this order:
   - eliminate the problem through architecture or API design,
   - add a lint rule or CI check,
   - add a type-level constraint,
   - only as a last resort, add a line here or in a skill.
3. Do **not** turn one-off feedback into a global rule unless Albert confirms it is durable.

---

## 6. Git, reviews and pull requests

### 6.1 Branches and PRs

- Flow: `main <- dev <- feat|fix|chore|docs/<short-name>`. Branch from `dev`.
- Conventional Commits, in English. Commit and push each closed work unit.
- **Atomic PRs** to `dev`: one coherent change that can be reviewed and reverted alone.
- PR description must contain:
  - **What & why**, with the ODD document and the `S#` specs covered
  - **How it was verified**: commands, output, links to workflow runs
  - **RDD outcome**
  - **Feature Map updated?** yes / not needed
  - **New constraint proposed?** if section 5.3 applied
- Merge policy: agents may merge into `dev` with green CI, verification evidence and RDD settled. **Only Albert merges `dev` into `main`.**
- Never force-push `main` or `dev`. Never bypass a failing check.

### 6.2 RDD after each committed work unit

```bash
gentle-ai review assess --cwd . --agent claude-code --base-ref <last reviewed boundary> --committed-only --json
```

- `review_due: true`: run `next_transition.command` exactly as returned, then follow its transitions.
- `review_due: false`: note the reason in the ODD log and continue.
- Consent prompts belong to Albert. Never grant them on his behalf.
- A failed assessment never means low risk.
- Changes to decide, record, the store or fork handling always get a review, even if the assessment says it is not due.
- RDD evidence does not authorize merges or releases.
- If the installed gentle-ai version behaves differently, follow its own documentation and update this section.

### 6.3 Parallel work

One agent per git worktree and branch. Do not run two agents on the same feature directory. Finish the shared types in `internal/core` before splitting work.

---

## 7. Skills and how they are maintained

Project skills live in `.claude/skills/`. Each one encodes a lesson from an **observed failure mode** of agents. Do not write skills in advance. Likely first ones: reading a raw strace log, building a fixture repo, verifying the Action in a real workflow.

### Eval playbook (run every time a skill is created or modified)

1. **Coordinator agent** writes a rubric of what the skill must achieve.
2. Coordinator spawns **N sub-agents**, each in its own directory with **neutral names**.
3. Each sub-agent performs a realistic task using the skill.
4. Coordinator scores every run against the rubric (0 to 10).
5. A **judge agent on a different model** cross-checks the scores.
6. Run across the models actually used here: Opus to orchestrate, Sonnet to implement, Haiku to review.
7. **Hill-climb** until the target score is reached or progress stalls, then report.

Store evals in `evals/`.

---

## 8. Local first, then CI and automations

- Trust a check locally before running it in GitHub Actions.
- skipproof runs on its own repository in `shadow` mode from milestone M4. Moving it to `enforce` is Albert's decision.
- Later automation, only once the soundness suite is trusted: a scheduled backtest on a fixed list of public repos to detect regressions.

Scale gradually: untrusted parallelism only burns tokens.

---

## 9. Project reference

- **Stack:** Go (single static binary), strace, git, GitHub REST API, composite GitHub Action.
- **Repo layout:**

```
cmd/skipproof/            entry point and wiring only
internal/core/            pure types and rules: observations, records, decisions
internal/features/        trace, record, decide, explain, backtest, doctor
internal/platform/        strace, git, github, store, filesystem
action.yml                composite Action
testdata/                 fixture repos and recorded API responses
evals/                    skill evals
odd/tasks/                ODD feature documents
docs/                     feature-map, prior-art, glossary, build-log
```

- **Environments:** local Linux, WSL2 or Docker; GitHub Actions `ubuntu-latest`. No servers, no production data.
- **Glossary (keep in `docs/glossary.md`):**
  - *Observation*: something a command read, listed or looked for and did not find.
  - *Record*: proof that a job passed with a given set of inputs.
  - *Decision*: `run` or `skip`, with a reason.
  - *Missed failure*: a job that would have been skipped but really failed.
  - *Shadow / enforce*: predict only / actually skip.
- **Language:** everything in the repo is in English. Talk to Albert in Spanish.
- **Owner:** Albert (`aam9063`).
- **Things you must never do:**
  - Publish a release, a package or the Marketplace listing without Albert's approval.
  - Open issues, PRs or comments in repositories that are not ours without his approval.
  - Commit, print or log secrets, or store environment variable values in records.
  - Weaken a safety rule, delete a soundness test or default to `skip` to make a check pass.
  - Publish numbers that were not measured, or claim novelty that `docs/prior-art.md` does not support.
