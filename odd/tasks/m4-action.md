# M4: GitHub Action

Size: large. Branch: `feat/m4-action`.

## Specs

- **S1** A composite action with four commands: `setup`, `decide`, `record`, `save`.
- **S2** Modes `shadow` and `enforce` come from `.skipproof.json`. In `shadow` nothing is skipped.
- **S3** `decide` writes the job summary and keeps one comment per pull request up to date. A read-only token is not an error.
- **S4** Records are only taken from runs of the default branch (`BRIEF.md` section 7 rule 3).
- **S5** Any failure of the action leaves every job running.
- **S6** This repository uses it in its own CI in `shadow`.

## Tasks

- [x] T1 (S4): `fetch`, which reads the records of a default branch run.
- [x] T2 (S3): `decide --summary`.
- [x] T3 (S1, S5): `action.yml`.
- [x] T4 (S6): own CI and verification on a real pull request.

## Log

- **L1** Original request, verbatim: "no pares hasta terminar el proyecto", with "Te autorizo rdd y solo haz terminar el proyecto pero nada de release ni publicar en marketplace".
- **L2** 2026-12-29. Started although the M3 evaluation is incomplete and no measured repository reaches the 20% bar (`docs/evaluation.md`). The owner has the data; the decision stays open.
- **L3** 2026-12-29. The Actions cache is not used as the store, unlike `BRIEF.md` section 6: a pull request reads its own cache scope first, so one commit could save a forged record that the next one trusts. Records travel as artifacts, and their run is checked by API for event, branch and repository.
- **L4** 2026-12-29. No release exists, so the action builds skipproof from the source of the pinned commit instead of downloading a binary.
- **L5** 2026-12-29. `fetch`, `decide --summary` and `action.yml` written; actionlint and zizmor pass. In this repository only `check` is gated.
- **L6** 2026-12-29. RDD lineage review-9e4c3db005bfe7be approved and acknowledged. Fixed afterwards: a failed fetch wrote some records, an unknown command passed, a failed upload failed the job.
- **L7** 2026-12-29. On the push to `dev` (run 52626705628) `check` was traced and recorded, 254 inputs, and `publish records` uploaded `skipproof-records`.
- **L8** 2026-12-29. Pull request 10 changed only this file: the comment said `check run (would skip) inputs-unchanged`, and `check` ran and passed. Deciding job 26 s, `check` 106 s.
- **L9** Pending: `BRIEF.md` M4 asks for a skip verified in `enforce` with a required check in a test repository. No repository was created and this one stays in `shadow`, so that is not verified.
