# skipproof

Prove which CI jobs you can skip, before you skip them.

skipproof records what a job really read while it passed on your default branch
(file contents, directory listings and files it looked for and did not find).
On a pull request it says whether any of that changed. Before you skip anything,
it replays your past pull requests and tells you whether skipping is worth it.

## Start with the answer for your repository

This is the report on skipproof's own repository, measured on 2026-12-29:

```console
$ skipproof backtest --prs 50 --repo aam9063/skipproof
# skipproof backtest: aam9063/skipproof

**Not worth it: the median wait would have grown 11%.**

| | |
|---|---|
| Pull requests evaluated | 9 |
| PR wait (p50) | 2m 07s  ->  2m 22s |
| PR wait (p90) | 3m 07s  ->  3m 09s |
| Runner minutes | 28  ->  35 |
| Jobs that would have been skipped | 1 of 9 |
| Failures that would have been missed | 0 |
| Could not evaluate | 0 PRs |
```

It assumes a 30 s deciding job (the one observed run took 26 s). Reproduce it
from a clone at commit `2b5d3ff` on Linux:

```bash
make build && make tools
export GOFLAGS=-buildvcs=false
./bin/skipproof trace --job check -- make check
./bin/skipproof record --job check
./bin/skipproof backtest --prs 50 --repo aam9063/skipproof
```

The numbers move as pull requests are merged.

**No repository measured so far reaches a 20% lower median wait**, and no
repository with a long pipeline has been measured yet. See
[docs/evaluation.md](docs/evaluation.md). Run the backtest before adopting it.

## Install

No release exists. Build from source with Go (version in `go.mod`):

```bash
git clone https://github.com/aam9063/skipproof
cd skipproof
make build            # writes ./bin/skipproof
./bin/skipproof doctor
```

Tracing needs Linux and `strace`.

[Five-minute guide](docs/guide.md): local backtest, then the GitHub Action in
`shadow` mode.

## Limits

- A skip means the recorded inputs did not change. It does not mean nothing can
  fail: time, remote services and randomness are not inputs.
- A job is never reusable if it uses the network outside loopback, a local
  service or socket it did not start, Docker or `io_uring`, or reads an untracked
  file that no traced step created.
- Records expire after 7 days and are tied to the OS, architecture and runner
  image.
- Jobs whose names suggest deploy, release, publish, signing or security are
  never skipped. The default branch always runs everything.
- Matrix jobs should not be gated: one instance says nothing about the others.
- The backtest is an estimate: today's records judge old pull requests.
- `shadow` is the default and skips nothing. `enforce` has end-to-end tests but
  has not been verified in a real workflow with required checks.
- Tracing has a cost, above 30% on the small fixtures:
  [docs/performance.md](docs/performance.md).

## Comparison and prior art

Tracing with `strace` and skipping work whose inputs did not change is not new.
What was read, and what was not, is in [docs/prior-art.md](docs/prior-art.md).

- [Click CI](https://github.com/grapefruit0205/click/tree/main/ci) records under
  `strace` on the default branch and skips steps on pull requests. It already
  separates reads, missing lookups and listings.
- [besmiralia/skiptrace](https://github.com/besmiralia/skiptrace) skips tests or
  a command from traced inputs.
- [Vite Task](https://github.com/voidzero-dev/vite-plus) tracks reads, missing
  files and listings for its task cache.
- [thulite-ai/skiptrace](https://github.com/thulite-ai/skiptrace) audits path
  filters against `strace` observations.
- [DiffCI](https://github.com/DiffCI/core) and Develocity Predictive Test
  Selection select tests and replay history to estimate the effect.

The limited search behind that document found no tool offering both a backtest
over past pull requests with their real job results and job-level skipping. That
does not prove none exists.

## License

MIT
