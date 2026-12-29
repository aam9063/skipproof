# Five-minute guide

## 1. Say which jobs may be skipped

`.skipproof.json`, committed at the root:

```json
{
  "schema_version": 1,
  "default_branch": "main",
  "mode": "shadow",
  "jobs": {
    "test": {
      "check": "unit tests",
      "dependencies": [{ "path": "node_modules", "lockfile": "package-lock.json" }]
    }
  }
}
```

| Field | Meaning |
|---|---|
| `jobs.<id>` | A job that may be skipped. Others always run |
| `check` | The job name GitHub shows, when it differs from the id |
| `dependencies` | Installed directories that a lockfile fully determines |
| `env` | Environment variables that change the result. Stored as hashes |
| `traced_steps` | Number of traced steps, when the job has more than one |
| `mode` | `shadow` (default) predicts; `enforce` skips |
| `record_ttl_days` | Default 7 |
| `sample_percent` | Skips that run anyway in `enforce`. Default 5 |

Unknown fields are rejected. The `skipproof` job needs the same values of the
declared `env` variables as the job it decides on.

## 2. Ask whether it is worth it

On Linux, on the default branch, with dependencies installed and tool caches
cold:

```bash
skipproof trace --job test -- npm test
skipproof record --job test
skipproof backtest --prs 50 --repo owner/name
```

`record` says why when a job cannot be reused. The token is taken from
`GITHUB_TOKEN` or `gh auth token`.

## 3. Add the Action, in shadow

No release exists, so pin a commit. The action builds skipproof from it.

```yaml
on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  skipproof:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      actions: read
      pull-requests: write
    outputs:
      skip: ${{ steps.decide.outputs.skip }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: aam9063/skipproof@<commit-sha>
        id: decide
        with:
          command: decide

  test:
    name: unit tests
    needs: skipproof
    if: ${{ !cancelled() && !contains(needs.skipproof.outputs.skip, '"test"') }}
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: aam9063/skipproof@<commit-sha>
        with:
          command: setup
      - run: npm ci
      - run: skipproof trace --job test -- npm test
      - uses: aam9063/skipproof@<commit-sha>
        with:
          command: record
          job: test

  publish-records:
    needs: test
    if: ${{ !cancelled() && github.event_name == 'push' && github.ref == 'refs/heads/main' }}
    runs-on: ubuntu-latest
    permissions:
      contents: read
      actions: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: aam9063/skipproof@<commit-sha>
        with:
          command: save
```

Keep `!cancelled()`: without it a failed `skipproof` job skips `test`, and
GitHub reports a skipped job as successful.

Trace every step that does the job's work. Do not turn on dependency or tool
caches in a traced job: a warm cache hides reads.

## 4. Read the predictions

Each pull request gets one comment and a job summary with, per job, the decision
and the file that caused it. `run (would skip)` is a prediction: check that
those runs keep passing. `skipproof explain <job>` shows what changed.

Switch to `"mode": "enforce"` only when you trust the predictions. Records made
under the old configuration stop matching, so the default branch has to run once
first.
