package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type fakeEnv struct {
	os       string
	missing  map[Tool]bool
	workTree bool
	treeErr  error
}

func (f fakeEnv) OS() string { return f.os }

func (f fakeEnv) ToolVersion(_ context.Context, t Tool) (string, error) {
	if f.missing[t] {
		return "", errors.New("not found")
	}
	return string(t) + " version 1.0", nil
}

func (f fakeEnv) InWorkTree(context.Context) (bool, error) { return f.workTree, f.treeErr }

func healthy() fakeEnv { return fakeEnv{os: "linux", workTree: true} }

func statuses(r Report) map[string]Status {
	m := map[string]Status{}
	for _, c := range r.Checks {
		m[c.Name] = c.Status
	}
	return m
}

func TestDiagnose(t *testing.T) {
	cases := []struct {
		name  string
		env   fakeEnv
		check string
		want  Status
		ok    bool
	}{
		{"healthy", healthy(), "strace", StatusOK, true},
		{"git missing", fakeEnv{os: "linux", workTree: true, missing: map[Tool]bool{Git: true}}, "git", StatusFail, false},
		{"strace missing on linux", fakeEnv{os: "linux", workTree: true, missing: map[Tool]bool{Strace: true}}, "strace", StatusFail, false},
		{"strace missing elsewhere", fakeEnv{os: "darwin", workTree: true, missing: map[Tool]bool{Strace: true}}, "strace", StatusWarn, true},
		{"not linux", fakeEnv{os: "darwin", workTree: true}, "os", StatusWarn, true},
		{"outside a work tree", fakeEnv{os: "linux"}, "work-tree", StatusFail, false},
		{"work tree probe error", fakeEnv{os: "linux", workTree: true, treeErr: errors.New("boom")}, "work-tree", StatusFail, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := Diagnose(context.Background(), tc.env)
			if got := statuses(r)[tc.check]; got != tc.want {
				t.Errorf("check %q = %q, want %q", tc.check, got, tc.want)
			}
			if r.OK != tc.ok {
				t.Errorf("OK = %v, want %v", r.OK, tc.ok)
			}
		})
	}
}

func TestRun(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  fakeEnv
		code int
	}{
		{"healthy", nil, healthy(), ExitOK},
		{"failing check", nil, fakeEnv{os: "linux"}, ExitUnhealthy},
		{"unknown flag", []string{"--nope"}, healthy(), ExitUsage},
		{"stray argument", []string{"extra"}, healthy(), ExitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if got := Run(context.Background(), tc.args, tc.env, &out, &errOut); got != tc.code {
				t.Errorf("exit = %d, want %d (stderr: %s)", got, tc.code, errOut.String())
			}
		})
	}
}

func TestRunJSON(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run(context.Background(), []string{"--json"}, healthy(), &out, &errOut); code != ExitOK {
		t.Fatalf("exit = %d, stderr: %s", code, errOut.String())
	}
	var r struct {
		SchemaVersion int  `json:"schema_version"`
		OK            bool `json:"ok"`
		Checks        []struct{ Name, Status, Detail string }
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if r.SchemaVersion != 1 || !r.OK || len(r.Checks) != 4 {
		t.Errorf("unexpected report: %s", out.String())
	}
}
