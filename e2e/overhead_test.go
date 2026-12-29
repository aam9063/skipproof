//go:build e2e && linux

package e2e

import (
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"
)

func median(t *testing.T, runs int, once func()) time.Duration {
	t.Helper()
	times := make([]time.Duration, runs)
	for i := range times {
		start := time.Now()
		once()
		times[i] = time.Since(start)
	}
	slices.Sort(times)
	return times[runs/2]
}

// TestOverhead compares traced and plain runs with the same cold caches. It only
// measures: timings on shared machines are too noisy to assert.
func TestOverhead(t *testing.T) {
	if os.Getenv("SKIPPROOF_OVERHEAD") == "" {
		t.Skip("set SKIPPROOF_OVERHEAD=1 to measure")
	}
	for _, tc := range []struct {
		fixture string
		command []string
	}{
		{"node-basic", []string{"node", "--test"}},
		{"python-basic", []string{"python3", "-m", "unittest", "-q"}},
		{"go-basic", []string{"go", "test", "./..."}},
	} {
		dir := repository(t, tc.fixture)
		plain := median(t, 5, func() {
			cmd := exec.Command(tc.command[0], tc.command[1:]...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOCACHE="+t.TempDir(), "PYTHONDONTWRITEBYTECODE=1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
		tracedTime := median(t, 5, func() { traced(t, dir, tc.command...) })
		t.Logf("%-13s plain %v  traced %v  overhead %+.0f%%", tc.fixture,
			plain.Round(time.Millisecond), tracedTime.Round(time.Millisecond),
			100*(float64(tracedTime)/float64(plain)-1))
	}
}
