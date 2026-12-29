package fetch

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/aam9063/skipproof/internal/core"
)

type files map[string]string

func (f files) Root(context.Context) (string, error) { return "/w", nil }
func (f files) Write(path string, data []byte) error { f[path] = string(data); return nil }
func (f files) ReadFile(path string) ([]byte, error) {
	if content, ok := f[path]; ok {
		return []byte(content), nil
	}
	return nil, fs.ErrNotExist
}

type source struct {
	runs     []Run
	archives map[int64][]byte
	asked    []int64
	err      error
}

func (s *source) Runs(context.Context, string, string) ([]Run, error) { return s.runs, s.err }
func (s *source) Archive(_ context.Context, run int64, name string) ([]byte, error) {
	s.asked = append(s.asked, run)
	if name != Artifact {
		return nil, errors.New("wrong artifact")
	}
	return s.archives[run], nil
}

func archive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, content := range entries {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func record(t *testing.T, job string) string {
	t.Helper()
	data, err := json.Marshal(core.Record{SchemaVersion: core.SchemaVersion, Job: job})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func command(f files, s *source, args ...string) (int, string) {
	env := map[string]string{"GITHUB_REPOSITORY": "o/r", "GITHUB_WORKFLOW_REF": "o/r/.github/workflows/ci.yml@refs/pull/1/merge"}
	var out, errOut bytes.Buffer
	deps := Deps{
		Workspace: f,
		Env:       func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		Open:      func(context.Context, string) (Source, error) { return s, nil },
	}
	code := Command(context.Background(), args, deps, &out, &errOut)
	return code, out.String() + errOut.String()
}

func config() files {
	return files{"/w/.skipproof.json": `{"schema_version":1,"default_branch":"main","jobs":{"unit":{},"e2e":{}}}`}
}

func TestOnlyTheDefaultBranchPublishes(t *testing.T) {
	good := archive(t, map[string]string{"unit.json": record(t, "unit"), "../evil.json": "x", "other.json": "x"})
	s := &source{
		runs: []Run{
			{ID: 1, Event: "pull_request", Branch: "main", Repository: "fork/r"},
			{ID: 2, Event: "pull_request", Branch: "main", Repository: "o/r"},
			{ID: 3, Event: "push", Branch: "feature", Repository: "o/r"},
			{ID: 4, Event: "push", Branch: "main", Repository: "fork/r"},
			{ID: 5, Event: "push", Branch: "main", Repository: "o/r"}, // published nothing
			{ID: 6, Event: "schedule", Branch: "main", Repository: "o/r"},
		},
		archives: map[int64][]byte{1: good, 2: good, 3: good, 4: good, 6: good},
	}
	f := config()
	code, out := command(f, s, "--out", "/r")
	if code != ExitOK || !slices.Equal(s.asked, []int64{5, 6}) || !strings.Contains(out, "1 record(s) from run 6") {
		t.Fatalf("exit %d, asked %v, %s", code, s.asked, out)
	}
	want := []string{"/r/unit.json", "/w/.skipproof.json"}
	if got := slices.Sorted(maps.Keys(f)); !slices.Equal(got, want) {
		t.Errorf("wrote %v", got)
	}
}

func TestFetchWithoutRecords(t *testing.T) {
	if code, out := command(config(), &source{}, "--out", "/r"); code != ExitOK || !strings.Contains(out, "no records") {
		t.Errorf("%d %s", code, out)
	}
	cases := map[string]struct {
		f    files
		s    *source
		args []string
		code int
	}{
		"no out":    {config(), &source{}, nil, ExitUsage},
		"no config": {files{}, &source{}, []string{"--out", "/r"}, ExitInternal},
		"api":       {config(), &source{err: errors.New("down")}, []string{"--out", "/r"}, ExitInternal},
		"forged": {config(), &source{
			runs:     []Run{{ID: 1, Event: "push", Branch: "main", Repository: "o/r"}},
			archives: map[int64][]byte{1: archive(t, map[string]string{"unit.json": record(t, "e2e")})},
		}, []string{"--out", "/r"}, ExitInternal},
	}
	for name, tc := range cases {
		if code, out := command(tc.f, tc.s, tc.args...); code != tc.code {
			t.Errorf("%s: exit %d, %s", name, code, out)
		}
	}
}

// A failed fetch must not leave records that a later decide would use.
func TestABadArchiveWritesNothing(t *testing.T) {
	s := &source{
		runs:     []Run{{ID: 1, Event: "push", Branch: "main", Repository: "o/r"}},
		archives: map[int64][]byte{1: archive(t, map[string]string{"e2e.json": record(t, "e2e"), "unit.json": "not a record"})},
	}
	f := config()
	if code, out := command(f, s, "--out", "/r"); code != ExitInternal || len(f) != 1 {
		t.Errorf("exit %d, %d files, %s", code, len(f), out)
	}
}
