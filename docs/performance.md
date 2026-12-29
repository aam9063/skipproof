# Performance

## Tracing overhead

Measured 2026-12-29 in a 4-core Linux container (`strace` 6.8, Node 22.24,
Python 3.13, Go 1.27). Median of 5 runs, cold tool caches on both sides.

Reproduce: `make build && SKIPPROOF_OVERHEAD=1 go test -count=1 -tags e2e -run Overhead -v ./e2e`

| Fixture | Plain | Traced | Overhead |
|---|---|---|---|
| node-basic | 75 ms | 102 ms | +35 % |
| python-basic | 42 ms | 97 ms | +131 % |
| go-basic (cold `GOCACHE`) | 5.76 s | 7.87 s | +37 % |

All three are above the 30 % budget. Findings:

- Starting `skipproof` and `strace` costs under 10 ms.
- The rest is paid per file system call, each of which stops the process.
  Importing `unittest` alone goes from 36 ms to 74 ms under plain `strace`.
  Short commands dominated by module lookups are the worst case.
- Decoding descriptors (`-y`) adds nothing measurable.

The fixtures are tiny, so these percentages do not predict real suites. Tracing
runs only on the default branch. Measure real repositories in M3.

## decide

Budget: under 2 s on 50,000 files, excluding checkout. Measured 2026-12-29 on
the same container: 237 ms end to end (`go test -tags e2e -run LargeRepository -v ./e2e`),
of which the comparison itself is 15 ms with 5,000 recorded inputs
(`go test -run '^$' -bench Changed50k ./internal/core`).
