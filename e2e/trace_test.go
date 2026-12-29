//go:build e2e && linux

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aam9063/skipproof/internal/core"
	"github.com/aam9063/skipproof/internal/platform"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	identity := []string{"-C", dir, "-c", "user.name=fixture", "-c", "user.email=fixture@invalid"}
	out, err := exec.Command("git", append(identity, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repository copies a fixture into its own git repository with one commit.
func repository(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join("..", "testdata", "repos", fixture)
	if out, err := exec.Command("cp", "-R", source+"/.", dir).CombinedOutput(); err != nil {
		t.Fatalf("copy fixture: %v\n%s", err, out)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "fixture")
	return dir
}

func traced(t *testing.T, dir string, command ...string) (core.Document, int) {
	t.Helper()
	out := t.TempDir()
	args := append([]string{"trace", "--job", "job", "--out", out, "--"}, command...)
	_, code := run(t, dir, args...)
	documents, err := filepath.Glob(filepath.Join(out, "job", "*.json"))
	if err != nil || len(documents) != 1 {
		t.Fatalf("documents = %v, %v", documents, err)
	}
	data, err := os.ReadFile(documents[0])
	if err != nil {
		t.Fatal(err)
	}
	var document core.Document
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	return document, code
}

func tree(t *testing.T, dir, revision string) core.Tree {
	t.Helper()
	tree, err := platform.System{}.Tree(context.Background(), dir, revision)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func appendTo(path, text string) (err error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = f.WriteString(text)
	return err
}

// mutate changes the one thing the observation depends on. It reports false
// when nothing can change it.
func mutate(t *testing.T, dir string, o core.Observation) bool {
	t.Helper()
	if o.Path == ".git" || strings.HasPrefix(o.Path, ".git/") {
		return false // every checkout has a git directory, tracked by no commit
	}
	path := filepath.Join(dir, o.Path)
	info, statErr := os.Lstat(path)
	var err error
	switch {
	case o.Kind == core.KindAbsent:
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte("new\n"), 0o644)
		}
	case o.Kind == core.KindListing:
		err = os.WriteFile(filepath.Join(path, "added-by-test"), []byte("new\n"), 0o644)
	case statErr != nil:
		err = statErr
	case o.Path == ".":
		return false // the root of a work tree always exists and is a directory
	case info.Mode()&fs.ModeSymlink != 0:
		if err = os.Remove(path); err == nil {
			err = os.Symlink("elsewhere", path)
		}
	case o.Kind == core.KindContent && !info.IsDir():
		err = appendTo(path, "\nchanged\n")
	default: // existence, including a directory opened as a file
		git(t, dir, "rm", "-rq", "--", o.Path)
	}
	if err != nil {
		t.Fatalf("mutate %v: %v", o, err)
	}
	return true
}

func checkSound(t *testing.T, dir string, observations []core.Observation) {
	t.Helper()
	base := git(t, dir, "rev-parse", "HEAD")
	baseTree := tree(t, dir, base)
	if changes := core.Diff(observations, baseTree, baseTree); len(changes) != 0 {
		t.Errorf("unchanged commit reports changes: %v", changes)
	}
	for _, o := range observations {
		git(t, dir, "reset", "-q", "--hard", base)
		git(t, dir, "clean", "-qfdx")
		if !mutate(t, dir, o) {
			continue
		}
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-qm", "mutation")
		if len(core.Diff(observations, baseTree, tree(t, dir, "HEAD"))) == 0 {
			t.Errorf("changing %s %q went unnoticed", o.Kind, o.Path)
		}
	}
}

func TestFixtures(t *testing.T) {
	cases := []struct {
		fixture string
		command []string
		inputs  []core.Observation // a sample that must be recorded
		ignored string             // editing this file must not matter
	}{
		{"node-basic", []string{"node", "--test"}, []core.Observation{
			{Path: "shared/m.js", Kind: core.KindContent},
			{Path: "docs", Kind: core.KindListing},
			{Path: "src/package.json", Kind: core.KindAbsent},
		}, "docs/guide.md"},
		{"python-basic", []string{"python3", "-m", "unittest", "-q"}, []core.Observation{
			{Path: "pkg/calc.py", Kind: core.KindContent},
			{Path: "tests", Kind: core.KindListing},
		}, "docs/guide.md"},
		{"go-basic", []string{"go", "test", "./..."}, []core.Observation{
			{Path: "calc/calc.go", Kind: core.KindContent},
			{Path: "calc/testdata/want.txt", Kind: core.KindContent},
			{Path: "go.work", Kind: core.KindAbsent},
		}, "docs/guide.md"},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			dir := repository(t, tc.fixture)
			document, code := traced(t, dir, tc.command...)
			if code != 0 || len(document.Issues) != 0 {
				t.Fatalf("exit %d, issues %v", code, document.Issues)
			}
			for _, want := range tc.inputs {
				if !slices.Contains(document.Observations, want) {
					t.Errorf("missing input %v in %v", want, document.Observations)
				}
			}
			git(t, dir, "reset", "-q", "--hard")
			git(t, dir, "clean", "-qfdx")
			checkSound(t, dir, document.Observations)

			git(t, dir, "reset", "-q", "--hard", git(t, dir, "rev-list", "--max-parents=0", "HEAD"))
			base := tree(t, dir, "HEAD")
			if err := appendTo(filepath.Join(dir, tc.ignored), "more\n"); err != nil {
				t.Fatal(err)
			}
			git(t, dir, "commit", "-qam", "unrelated")
			if changes := core.Diff(document.Observations, base, tree(t, dir, "HEAD")); len(changes) != 0 {
				t.Errorf("unrelated edit reports %v", changes)
			}
		})
	}
}

func TestMandatoryCases(t *testing.T) {
	dir := repository(t, "cases")
	document, code := traced(t, dir, "python3", "cases.py")
	if code != 3 || len(document.Issues) != 0 {
		t.Fatalf("exit %d, issues %v", code, document.Issues)
	}
	for _, want := range []core.Observation{
		{Path: "data/via_fd.txt", Kind: core.KindContent}, // descriptor-relative
		{Path: "link.txt", Kind: core.KindContent},        // the symbolic link
		{Path: "data/target.txt", Kind: core.KindContent}, // and its target
		{Path: "before.txt", Kind: core.KindContent},      // renamed away
		{Path: "missing.txt", Kind: core.KindAbsent},
		{Path: "listed", Kind: core.KindListing},
		{Path: "child.txt", Kind: core.KindContent}, // read by a subprocess
	} {
		if !slices.Contains(document.Observations, want) {
			t.Errorf("missing input %v in %v", want, document.Observations)
		}
	}
	for _, o := range document.Observations {
		if strings.HasPrefix(o.Path, "out.") || o.Path == "after.txt" {
			t.Errorf("a file the command produced is recorded as an input: %v", o)
		}
	}
	git(t, dir, "reset", "-q", "--hard")
	git(t, dir, "clean", "-qfdx")
	checkSound(t, dir, document.Observations)
}

func TestSignals(t *testing.T) {
	dir := repository(t, "cases")
	document, code := traced(t, dir, "sh", "-c", "kill -TERM $$")
	if code != 143 || document.ExitCode != 143 {
		t.Errorf("exit = %d, document %d, want 143", code, document.ExitCode)
	}
}

func TestNetwork(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, script, code string
	}{
		{"service the job did not start", "import socket; socket.create_connection(('127.0.0.1', " + port + "), 1)", core.IssueLocalService},
		{"external address", "import socket; s = socket.socket(); s.settimeout(0.2); s.connect_ex(('192.0.2.1', 9))", core.IssueExternalNetwork},
		{"server the job started", "import socket; s = socket.create_server(('127.0.0.1', 0)); socket.create_connection(s.getsockname(), 1)", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := repository(t, "cases")
			document, code := traced(t, dir, "python3", "-c", tc.script)
			var codes []string
			for _, i := range document.Issues {
				codes = append(codes, i.Code)
			}
			var want []string
			if tc.code != "" {
				want = []string{tc.code}
			}
			if code != 0 || !slices.Equal(codes, want) {
				t.Errorf("exit %d, issues %v, want %v", code, document.Issues, want)
			}
		})
	}
}

// A supervisor signals only skipproof, with the null device as standard input.
func TestSignalSentToSkipproof(t *testing.T) {
	dir := repository(t, "cases")
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(binary(t), "trace", "--job", "job", "--out", t.TempDir(), "--",
		"sh", "-c", "touch "+ready+"; exec sleep 20")
	cmd.Dir = dir
	// A supervisor has no controlling terminal to deliver signals through.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	start := time.Now()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 143 || time.Since(start) > 10*time.Second {
		t.Errorf("after %v: %v, want exit 143 at once", time.Since(start), err)
	}
}

func TestCommandThatCannotRun(t *testing.T) {
	dir := repository(t, "cases")
	if _, code := run(t, dir, "trace", "--job", "job", "--out", t.TempDir(), "--", "no-such-command"); code != 3 {
		t.Errorf("exit = %d, want 3", code)
	}
}
