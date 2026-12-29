//go:build e2e && linux

package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// decide must take under 2 s on a repository with 50,000 files (AGENTS.md
// section 4).
func TestDecideOnALargeRepository(t *testing.T) {
	dir := project(t, enforce)
	for i := range 50000 {
		write(t, dir, fmt.Sprintf("bulk/d%d/f%d.txt", i%500, i), "x\n")
	}
	commit(t, dir)
	passOnMain(t, dir, onMain, script)
	start := time.Now()
	got := decision(t, dir, onPull)
	elapsed := time.Since(start)
	t.Logf("decide on 50,000 files: %v", elapsed.Round(time.Millisecond))
	expectDecision(t, got, "skip", core.ReasonInputsUnchanged, "")
	if elapsed > 2*time.Second {
		t.Errorf("decide took %v, want under 2s", elapsed)
	}
}
