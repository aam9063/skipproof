//go:build e2e && linux

package e2e

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aam9063/skipproof/internal/core"
	"github.com/aam9063/skipproof/internal/features/decide"
	"github.com/aam9063/skipproof/internal/features/explain"
)

// skipproof runs the binary with a controlled GitHub environment: none of the
// variables of the machine running the tests leak into it.
func skipproof(t *testing.T, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(binary(t), args...)
	cmd.Dir = dir
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "GITHUB_") && !strings.HasPrefix(v, "RUNNER_") && !strings.HasPrefix(v, "Image") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return string(out) + string(exit.Stderr), exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return string(out), 0
}

var (
	runner = []string{"GITHUB_ACTIONS=true", "ImageOS=ubuntu24", "ImageVersion=1"}
	onMain = append(slices.Clone(runner), "GITHUB_EVENT_NAME=push", "GITHUB_REF=refs/heads/main")
	onPull = append(slices.Clone(runner), "GITHUB_EVENT_NAME=pull_request", "GITHUB_REF=refs/pull/1/merge")
)

func write(t *testing.T, dir, path, content string) {
	t.Helper()
	full := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "change")
}

// project is a repository with one job that reads src/a.txt and lists docs.
func project(t *testing.T, config string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, ".gitignore", ".skipproof/\nbuild/\n")
	write(t, dir, core.ConfigPath, config)
	write(t, dir, ".github/workflows/ci.yml", "jobs: {}\n")
	write(t, dir, "src/a.txt", "a\n")
	write(t, dir, "docs/guide.md", "guide\n")
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir)
	return dir
}

const (
	enforce = `{"schema_version":1,"mode":"enforce","sample_percent":0,"jobs":{"unit":{"env":["FLAVOUR"]}}}`
	script  = "cat src/a.txt >/dev/null && ls docs >/dev/null"
)

func passOnMain(t *testing.T, dir string, env []string, command string) (string, int) {
	t.Helper()
	if out, code := skipproof(t, dir, env, "trace", "--job", "unit", "--", "sh", "-c", command); code != 0 {
		t.Fatalf("trace: %d %s", code, out)
	}
	return skipproof(t, dir, env, "record", "--job", "unit")
}

func decision(t *testing.T, dir string, env []string) decide.Job {
	t.Helper()
	out, code := skipproof(t, dir, env, "decide", "--json")
	if code != 0 {
		t.Fatalf("decide: %d %s", code, out)
	}
	var report decide.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Jobs) != 1 {
		t.Fatalf("report %v: %s", err, out)
	}
	return report.Jobs[0]
}

func expectDecision(t *testing.T, got decide.Job, verdict string, reason core.Reason, path string) {
	t.Helper()
	if got.Decision != verdict || got.Reason != reason || got.Path != path {
		t.Errorf("decision = %+v, want %s %s %q", got, verdict, reason, path)
	}
}

func TestSoundnessEndToEnd(t *testing.T) {
	cases := []struct {
		name    string
		change  func(t *testing.T, dir string)
		env     []string
		verdict string
		reason  core.Reason
		path    string
	}{
		{"nothing changed", nil, onPull, "skip", core.ReasonInputsUnchanged, ""},
		{"file nobody read", func(t *testing.T, d string) { write(t, d, "docs/guide.md", "new\n") }, onPull, "skip", core.ReasonInputsUnchanged, ""},
		{"input edited", func(t *testing.T, d string) { write(t, d, "src/a.txt", "b\n") }, onPull, "run", core.ReasonInput, "src/a.txt"},
		{"listed directory grew", func(t *testing.T, d string) { write(t, d, "docs/new.md", "n\n") }, onPull, "run", core.ReasonInput, "docs"},
		{"workflow edited", func(t *testing.T, d string) { write(t, d, ".github/workflows/ci.yml", "jobs: {a: 1}\n") }, onPull, "run", core.ReasonInput, ".github/workflows/ci.yml"},
		{"on the default branch", nil, onMain, "run", core.ReasonNeverReused, ""},
		{"on a schedule", nil, append(slices.Clone(runner), "GITHUB_EVENT_NAME=schedule"), "run", core.ReasonNeverReused, ""},
		{"new runner image", nil, append(slices.Clone(onPull), "ImageVersion=2"), "run", core.ReasonPlatform, "linux/amd64 ubuntu24 2"},
		{"unnamed runner image", nil, append(slices.Clone(onPull), "ImageVersion=", "ImageOS="), "run", core.ReasonPlatform, "linux/amd64 "},
		{"declared variable set", nil, append(slices.Clone(onPull), "FLAVOUR=x"), "run", core.ReasonEnv, "FLAVOUR"},
	}
	dir := project(t, enforce)
	if out, code := passOnMain(t, dir, onMain, script); code != 0 || strings.Contains(out, "not reusable") {
		t.Fatalf("record: %d %s", code, out)
	}
	base := git(t, dir, "rev-parse", "HEAD")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			git(t, dir, "checkout", "-qB", "feature", base)
			if tc.change != nil {
				tc.change(t, dir)
				commit(t, dir)
			}
			want := tc.path
			if tc.reason == core.ReasonPlatform {
				want = strings.Replace(want, "amd64", goarch(t), 1)
			}
			expectDecision(t, decision(t, dir, tc.env), tc.verdict, tc.reason, want)
		})
	}
}

func goarch(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "env", "GOARCH").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestSoundnessOutputsAndExplain(t *testing.T) {
	dir := project(t, enforce)
	passOnMain(t, dir, onMain, script)
	output := filepath.Join(t.TempDir(), "output")
	for _, want := range []string{`skip=["unit"]`, `skip=[]`} {
		if out, code := skipproof(t, dir, onPull, "decide", "--github-output", output); code != 0 {
			t.Fatalf("decide: %d %s", code, out)
		}
		data, err := os.ReadFile(output)
		if err != nil || !strings.HasSuffix(string(data), want+"\n") {
			t.Errorf("output = %q, %v, want %s", data, err, want)
		}
		write(t, dir, "src/a.txt", "after "+want+"\n")
		commit(t, dir)
	}
	out, code := skipproof(t, dir, onPull, "explain", "unit", "--json")
	var report explain.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil || code != 0 {
		t.Fatalf("explain: %d %v %s", code, err, out)
	}
	// Some versions of cat also stat the file, which is a second input.
	others := slices.ContainsFunc(report.Changed, func(i explain.Input) bool { return i.Path != "src/a.txt" })
	if report.Decision != "run" || others || !slices.Contains(report.Changed, explain.Input{Path: "src/a.txt", Kind: core.KindContent}) {
		t.Errorf("report = %+v", report)
	}
}

func TestSoundnessShadowNeverSkips(t *testing.T) {
	dir := project(t, `{"schema_version":1,"sample_percent":0,"jobs":{"unit":{}}}`)
	passOnMain(t, dir, onMain, script)
	got := decision(t, dir, onPull)
	if got.Decision != "run" || !got.WouldSkip {
		t.Errorf("shadow decision = %+v", got)
	}
}

func TestSoundnessOnlyTheDefaultBranchRecords(t *testing.T) {
	dir := project(t, enforce)
	for name, env := range map[string][]string{"pull request": onPull, "other branch": append(slices.Clone(onMain), "GITHUB_REF=refs/heads/x")} {
		if out, code := passOnMain(t, dir, env, script); code != 1 {
			t.Errorf("%s: record exit %d %s", name, code, out)
		}
	}
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonNoRecord, "")
}

func TestSoundnessFailedRunDropsTheOldRecord(t *testing.T) {
	dir := project(t, enforce)
	passOnMain(t, dir, onMain, script)
	if _, code := skipproof(t, dir, onMain, "trace", "--job", "unit", "--", "sh", "-c", script+"; exit 1"); code != 1 {
		t.Fatalf("trace exit %d", code)
	}
	if out, code := skipproof(t, dir, onMain, "record", "--job", "unit"); code != 1 {
		t.Fatalf("record exit %d %s", code, out)
	}
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonNoRecord, "")
}

func TestSoundnessUnprovableInputs(t *testing.T) {
	cases := map[string]struct {
		setup   string // an untraced step before the traced one
		command string
		path    string
	}{
		"untracked file":        {"mkdir -p build && echo x > build/gen", "cat build/gen", "untracked-input build"},
		"file changed untraced": {"echo changed > src/a.txt", "cat src/a.txt", "modified-input src/a.txt"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := project(t, enforce)
			setup := exec.Command("sh", "-c", tc.setup)
			setup.Dir = dir
			if out, err := setup.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			passOnMain(t, dir, onMain, tc.command+" >/dev/null")
			git(t, dir, "checkout", "-q", "--", ".")
			got := decision(t, dir, onPull)
			if got.Decision != "run" || got.Reason != core.ReasonNotReusable || !strings.HasPrefix(got.Path, tc.path) {
				t.Errorf("decision = %+v, want %s", got, tc.path)
			}
		})
	}
}

func TestSoundnessErrorsAreNotSkips(t *testing.T) {
	dir := project(t, enforce)
	passOnMain(t, dir, onMain, script)
	write(t, dir, ".skipproof/records/unit.json", "{")
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonRecordInvalid, "")

	output := filepath.Join(t.TempDir(), "output")
	write(t, dir, core.ConfigPath, "{")
	commit(t, dir)
	if out, code := skipproof(t, dir, onPull, "decide", "--github-output", output); code != 3 {
		t.Errorf("exit = %d %s, want 3", code, out)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Errorf("a failed decision wrote an output: %v", err)
	}
}

// Rule 5: what the Docker daemon reads never shows in a trace.
func TestSoundnessRule5DockerSocket(t *testing.T) {
	dir := repository(t, "cases")
	daemon := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", daemon)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := listener.Close(); err != nil {
			t.Error(err)
		}
	})
	document, _ := traced(t, dir, "python3", "-c",
		"import socket; socket.socket(socket.AF_UNIX).connect('"+daemon+"')")
	if len(document.Issues) != 1 || document.Issues[0].Code != core.IssueUnixSocket {
		t.Errorf("issues = %v, want %s", document.Issues, core.IssueUnixSocket)
	}
}

// Rule 8: a warm tool cache would hide the reads it replaces.
func TestSoundnessRule8ColdCaches(t *testing.T) {
	dir := repository(t, "cases")
	t.Setenv("GOCACHE", "/tmp/warm-cache")
	_, code := traced(t, dir, "sh", "-c", `test "$GOCACHE" != /tmp/warm-cache && test "$PYTHONDONTWRITEBYTECODE" = 1`)
	if code != 0 {
		t.Errorf("the command saw the warm cache (exit %d)", code)
	}
}

func TestSoundnessForgedRecordInTheCommit(t *testing.T) {
	dir := project(t, enforce)
	passOnMain(t, dir, onMain, script)
	write(t, dir, "src/a.txt", "b\n")
	commit(t, dir)
	passOnMain(t, dir, onMain, script)
	git(t, dir, "add", "-f", ".skipproof/records/unit.json")
	git(t, dir, "commit", "-qm", "forge")
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonRecordInvalid, "")
}

func TestSoundnessNestedLocalActions(t *testing.T) {
	dir := project(t, enforce)
	write(t, dir, ".github/workflows/ci.yml", "jobs: {a: {steps: [{uses: ./tools/act}]}}\n")
	write(t, dir, "tools/act/action.yml", "runs:\n  steps:\n    - uses: ./tools/other\n")
	write(t, dir, "tools/other/action.yml", "runs: {}\n")
	commit(t, dir)
	passOnMain(t, dir, onMain, script)
	write(t, dir, "tools/other/action.yml", "runs: {changed: true}\n")
	commit(t, dir)
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonInput, "tools/other/action.yml")
}

func TestSoundnessARetryAfterAFailureRecords(t *testing.T) {
	dir := project(t, enforce)
	skipproof(t, dir, onMain, "trace", "--job", "unit", "--", "false")
	skipproof(t, dir, onMain, "record", "--job", "unit")
	if out, code := passOnMain(t, dir, onMain, script); code != 0 {
		t.Errorf("record after a retry: %d %s", code, out)
	}
}

func TestTraceRunsDespiteABrokenConfiguration(t *testing.T) {
	dir := project(t, "{")
	out, code := skipproof(t, dir, onMain, "trace", "--job", "unit", "--", "sh", "-c", "echo ran")
	if code != 0 || !strings.Contains(out, "ran") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// Rule 10: some of the skips of enforce run anyway.
func TestSoundnessSampledSkipsRun(t *testing.T) {
	dir := project(t, `{"schema_version":1,"mode":"enforce","sample_percent":100,"jobs":{"unit":{}}}`)
	passOnMain(t, dir, onMain, script)
	expectDecision(t, decision(t, dir, onPull), "run", core.ReasonSample, "")
}
