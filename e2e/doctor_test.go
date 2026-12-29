//go:build e2e

package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func binary(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../bin/skipproof")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("build the binary first (make build): %v", err)
	}
	return path
}

func run(t *testing.T, dir string, args ...string) ([]byte, int) {
	t.Helper()
	cmd := exec.Command(binary(t), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return out, 0
}

func TestDoctor(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	cases := []struct {
		name string
		dir  string
		args []string
		code int
	}{
		{"inside a repository", repo, []string{"doctor", "--json"}, 0},
		{"outside a repository", t.TempDir(), []string{"doctor", "--json"}, 1},
		{"unknown command", repo, []string{"nope"}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, code := run(t, tc.dir, tc.args...)
			if code != tc.code {
				t.Fatalf("exit = %d, want %d\n%s", code, tc.code, out)
			}
			if tc.code != 2 && !json.Valid(out) {
				t.Fatalf("invalid JSON: %s", out)
			}
		})
	}
}
