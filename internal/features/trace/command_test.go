package trace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

type fakeMachine struct {
	events    []core.Event
	exit      int
	traceErr  error
	rootErr   error
	writes    []string // every version of the document, in order
	writeErr  error
	failAfter int // writes that succeed before the store starts failing; 0 never
	raw       string
	ran       []string
}

func (f *fakeMachine) Root(context.Context) (string, error) { return "/w", f.rootErr }
func (f *fakeMachine) Readlink(string) (string, bool)       { return "", false }
func (f *fakeMachine) IsFile(string) bool                   { return false }

func (f *fakeMachine) Trace(_ context.Context, command []string, raw string) ([]core.Event, int, error) {
	f.ran, f.raw = command, raw
	return f.events, f.exit, f.traceErr
}

func (f *fakeMachine) Write(_ string, data []byte) error {
	f.writes = append(f.writes, string(data))
	if f.failAfter > 0 && len(f.writes) > f.failAfter {
		return errors.New("disk full")
	}
	return f.writeErr
}

func run(f *fakeMachine, args ...string) (int, string) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, Deps{Repo: f, Files: f, Tracer: f, Store: f, Now: time.Unix(1, 0)}, &out, &errOut)
	return code, errOut.String()
}

func document(t *testing.T, raw string) Document {
	t.Helper()
	var d Document
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatalf("invalid document: %v\n%s", err, raw)
	}
	return d
}

func TestRun(t *testing.T) {
	f := &fakeMachine{exit: 7, events: []core.Event{{Op: core.OpRead, Path: "/w/a"}}}
	code, errOut := run(f, "--job", "unit", "--", "npm", "test", "--", "-x")
	if code != 7 {
		t.Fatalf("exit = %d, want the command's 7 (%s)", code, errOut)
	}
	if !slices.Equal(f.ran, []string{"npm", "test", "--", "-x"}) {
		t.Errorf("ran %q", f.ran)
	}
	if len(f.writes) != 2 {
		t.Fatalf("writes = %d, want placeholder then result", len(f.writes))
	}
	before, after := document(t, f.writes[0]), document(t, f.writes[1])
	if len(before.Issues) != 1 || before.Issues[0].Code != core.IssueIncomplete {
		t.Errorf("placeholder must be non-reusable: %+v", before)
	}
	want := []core.Observation{{Path: "a", Kind: core.KindContent}}
	if after.SchemaVersion != 1 || after.Job != "unit" || after.ExitCode != 7 || !slices.Equal(after.Observations, want) || len(after.Issues) != 0 {
		t.Errorf("unexpected document: %+v", after)
	}
	if f.raw != "" {
		t.Errorf("raw trace kept without --keep-raw: %q", f.raw)
	}
}

func TestRunFailures(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		f      *fakeMachine
		code   int
		ran    bool
		writes int
	}{
		{"no job", []string{"--", "true"}, &fakeMachine{}, ExitUsage, false, 0},
		{"job escapes the directory", []string{"--job", "..", "--", "true"}, &fakeMachine{}, ExitUsage, false, 0},
		{"job with separator", []string{"--job", "a/b", "--", "true"}, &fakeMachine{}, ExitUsage, false, 0},
		{"no command", []string{"--job", "a"}, &fakeMachine{}, ExitUsage, false, 0},
		{"not a repository", []string{"--job", "a", "--", "true"}, &fakeMachine{rootErr: errors.New("x")}, ExitInternal, false, 0},
		{"store unwritable", []string{"--job", "a", "--", "true"}, &fakeMachine{writeErr: errors.New("x")}, ExitInternal, false, 1},
		{"tracer cannot start", []string{"--job", "a", "--", "true"}, &fakeMachine{traceErr: errors.New("x")}, ExitInternal, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _ := run(tc.f, tc.args...)
			if code != tc.code || (tc.f.ran != nil) != tc.ran || len(tc.f.writes) != tc.writes {
				t.Errorf("exit=%d ran=%v writes=%d, want %d %v %d", code, tc.f.ran != nil, len(tc.f.writes), tc.code, tc.ran, tc.writes)
			}
		})
	}
}

func TestRunKeepRaw(t *testing.T) {
	f := &fakeMachine{}
	if code, errOut := run(f, "--job", "a", "--keep-raw", "--json", "--out", "/o", "--", "true"); code != 0 {
		t.Fatal(errOut)
	}
	if f.raw != "/o/a/1000000000.strace" {
		t.Errorf("raw = %q", f.raw)
	}
}

func TestRunSummaryAndFailedSave(t *testing.T) {
	f := &fakeMachine{exit: 4}
	code, errOut := run(f, "--job", "a", "--json", "--", "true")
	var summary struct {
		SchemaVersion int `json:"schema_version"`
		ExitCode      int `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(errOut), &summary); err != nil || code != 4 || summary.SchemaVersion != 1 || summary.ExitCode != 4 {
		t.Errorf("exit %d, summary %q, %v", code, errOut, err)
	}
	// The command ran, so a failing final save keeps its exit code.
	broken := &fakeMachine{exit: 4, failAfter: 1}
	if code, _ := run(broken, "--job", "a", "--", "true"); code != 4 {
		t.Errorf("exit = %d, want 4", code)
	}
}
