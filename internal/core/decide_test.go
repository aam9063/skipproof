package core

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

var (
	now     = time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	machine = Platform{OS: "linux", Arch: "amd64", Image: "ubuntu-24.04 1"}
)

func blob(hash string) Entry { return Entry{Mode: "100644", Hash: hash} }

func baseTree() Tree {
	return Tree{
		ConfigPath: blob("c"), ".github/workflows/ci.yml": blob("w"), ".github/actions/setup/action.yml": blob("x"),
		"tools/act/action.yml": blob("t"), "src/a.js": blob("1"), "package-lock.json": blob("l"), "docs/g.md": blob("d"),
	}
}

func config(t *testing.T) Config {
	t.Helper()
	c, err := ParseConfig([]byte(`{"schema_version":1,"sample_percent":0,"jobs":{"unit":{"env":["NODE_ENV"]},"deploy-prod":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func document(obs ...Observation) Document {
	return Document{SchemaVersion: 1, Job: "unit", Commit: "abc", Env: []EnvHash{{"NODE_ENV", "h1"}}, Observations: obs}
}

func request(docs ...Document) RecordRequest {
	return RecordRequest{
		Job: "unit", Config: Job{TracedSteps: 1}, Commit: "abc", Now: now, Platform: machine,
		Env: []EnvHash{{"NODE_ENV", "h1"}}, Documents: docs, Tree: baseTree(),
		ActionSources: []string{"jobs:\n  unit:\n    steps:\n      - uses: ./tools/act\n"},
	}
}

func build(t *testing.T, req RecordRequest) Record {
	t.Helper()
	r, err := BuildRecord(req)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func situation(head Tree) Situation {
	return Situation{Job: "unit", Head: head, Now: now.Add(time.Hour), Platform: machine, Env: []EnvHash{{"NODE_ENV", "h1"}}}
}

func edit(change func(Tree)) Tree {
	t := baseTree()
	change(t)
	return t
}

var read = Observation{"src/a.js", KindContent}

func goodRecord(t *testing.T) Record { return build(t, request(document(read))) }

func expect(t *testing.T, d Decision, reason Reason) {
	t.Helper()
	if d.Reason() != reason || d.Skips() != (reason == ReasonInputsUnchanged) {
		t.Errorf("decision = %s %s %q, want reason %s", d.Verdict(), d.Reason(), d.Path(), reason)
	}
}

func TestZeroDecisionRuns(t *testing.T) {
	var d Decision
	if d.Skips() || d.Verdict() != "run" || d.Reason() != ReasonUnknownState {
		t.Errorf("zero decision = %s %s", d.Verdict(), d.Reason())
	}
}

func TestMatchingRecordSkips(t *testing.T) {
	r := goodRecord(t)
	expect(t, Evaluate(config(t), &r, situation(baseTree())), ReasonInputsUnchanged)
	expect(t, Evaluate(config(t), &r, situation(edit(func(t Tree) { t["docs/g.md"] = blob("new") }))), ReasonInputsUnchanged)
	expect(t, Evaluate(config(t), &r, situation(edit(func(t Tree) { t["src/a.js"] = blob("new") }))), ReasonInput)
}

func TestInvalidRecords(t *testing.T) {
	c := config(t)
	expect(t, Evaluate(c, nil, situation(baseTree())), ReasonNoRecord)
	for name, damage := range map[string]func(*Record){
		"schema":       func(r *Record) { r.SchemaVersion = 2 },
		"other job":    func(r *Record) { r.Job = "lint" },
		"no inputs":    func(r *Record) { r.Inputs = nil },
		"unknown kind": func(r *Record) { r.Inputs[0].Kind = "other"; r.Inputs[0].State = "" },
		"empty state":  func(r *Record) { r.Inputs = []Input{{Path: "gone", Kind: KindContent}} },
	} {
		r := goodRecord(t)
		damage(&r)
		if Evaluate(c, &r, situation(baseTree())).Skips() {
			t.Errorf("%s: skipped", name)
		}
	}
}

func TestRule1DefaultBranchRunsEverything(t *testing.T) {
	r := goodRecord(t)
	s := situation(baseTree())
	s.RunAll = true
	expect(t, Evaluate(config(t), &r, s), ReasonNeverReused)
}

func TestRule2OnlyListedAndNeverSensitiveJobs(t *testing.T) {
	r := goodRecord(t)
	s := situation(baseTree())
	s.Job, r.Job = "lint", "lint"
	expect(t, Evaluate(config(t), &r, s), ReasonNotConfigured)
	s.Job, r.Job = "deploy-prod", "deploy-prod"
	r.Env = nil
	expect(t, Evaluate(config(t), &r, s), ReasonSensitiveJob)
	for _, name := range []string{"Release", "publish-npm", "security-scan", "codeql", "sign"} {
		days := 7
		c := Config{Jobs: map[string]Job{name: {}}, RecordTTLDays: &days}
		s.Job, r.Job = name, name
		expect(t, Evaluate(c, &r, s), ReasonSensitiveJob)
	}
}

func TestRule3OnlyGreenRunsOfTheDefaultBranchRecord(t *testing.T) {
	cases := []struct {
		origin Origin
		want   bool
	}{
		{Origin{CI: true, Event: "push", Ref: "refs/heads/main"}, true},
		{Origin{CI: true, Event: "schedule", Ref: "refs/heads/main"}, true},
		{Origin{CI: true, Event: "pull_request", Ref: "refs/pull/1/merge"}, false},
		{Origin{CI: true, Event: "pull_request_target", Ref: "refs/heads/main"}, false},
		{Origin{CI: true, Event: "push", Ref: "refs/heads/feature"}, false},
		{Origin{CI: true, Event: "push", Ref: "refs/tags/main"}, false},
		{Origin{CI: true, Event: "push", Branch: "main"}, false},
		{Origin{Branch: "main"}, true},
		{Origin{Branch: "feature"}, false},
		{Origin{}, false},
	}
	for _, tc := range cases {
		if got := CanRecord(tc.origin, "main"); got != tc.want {
			t.Errorf("CanRecord(%+v) = %v", tc.origin, got)
		}
	}
	failed := document(read)
	failed.ExitCode = 1
	if _, err := BuildRecord(request(failed)); !errors.Is(err, ErrNotGreen) {
		t.Errorf("a failed job was recorded: %v", err)
	}
}

func TestRule3EveryStepIsTracedAtThisCommit(t *testing.T) {
	req := request(document(read))
	req.Config.TracedSteps = 2
	other := document(read)
	other.Commit = "def"
	for name, r := range map[string]Record{
		"missing step": build(t, req),
		"no documents": build(t, request()),
		"other commit": build(t, request(other)),
	} {
		if Evaluate(config(t), &r, situation(baseTree())).Skips() {
			t.Errorf("%s: skipped with issues %v", name, r.Issues)
		}
	}
}

func TestRule4WorkflowsActionsAndConfigAreAlwaysInputs(t *testing.T) {
	r := goodRecord(t)
	for _, path := range []string{ConfigPath, ".github/workflows/ci.yml", ".github/actions/setup/action.yml", "tools/act/action.yml"} {
		head := edit(func(t Tree) { t[path] = blob("new") })
		if Evaluate(config(t), &r, situation(head)).Skips() {
			t.Errorf("editing %s skipped", path)
		}
	}
	added := edit(func(t Tree) { t[".github/workflows/other.yml"] = blob("n") })
	expect(t, Evaluate(config(t), &r, situation(added)), ReasonInput)

	req := request(document(read))
	delete(req.Tree, ConfigPath)
	untracked := build(t, req)
	expect(t, Evaluate(config(t), &untracked, situation(req.Tree)), ReasonNotReusable)
}

func TestRule5IssuesAndUntrackedReadsAreNotReusable(t *testing.T) {
	for _, code := range []string{
		IssueExternalNetwork, IssueLocalService, IssueUnixSocket, IssueIOUring, IssuePtrace,
		IssueIncomplete, IssueUnparsed, IssueUnhandled, IssueRenamedDir, IssueFileHandle, IssueSymlinkLoop,
	} {
		d := document(read)
		d.Issues = []Issue{{Code: code}}
		r := build(t, request(d))
		expect(t, Evaluate(config(t), &r, situation(baseTree())), ReasonNotReusable)
	}
	r := build(t, request(document(read, Observation{"generated.js", KindContent})))
	expect(t, Evaluate(config(t), &r, situation(baseTree())), ReasonNotReusable)

	setup := SetupIssues([]Issue{{Code: IssueExternalNetwork}, {Code: IssueLocalService}, {Code: IssuePtrace}})
	if !slices.Equal(setup, []Issue{{Code: IssuePtrace}}) {
		t.Errorf("setup issues = %v", setup)
	}
}

func TestRule5FilesMadeByATracedStepAreAllowed(t *testing.T) {
	build1 := document(read)
	build1.Produced = []string{"dist"}
	r := build(t, request(build1, document(Observation{"dist/out.js", KindContent})))
	expect(t, Evaluate(config(t), &r, situation(baseTree())), ReasonInputsUnchanged)
}

func TestRule6DependenciesNeedATracedOrDeclaredSetup(t *testing.T) {
	uses := Observation{"node_modules/x/index.js", KindContent}
	undeclared := build(t, request(document(read, uses)))
	expect(t, Evaluate(config(t), &undeclared, situation(baseTree())), ReasonNotReusable)

	setup := document(Observation{"package-lock.json", KindContent})
	setup.Produced = []string{"node_modules"}
	traced := build(t, request(setup, document(read, uses)))
	declaredReq := request(document(read, uses))
	declaredReq.Config.Dependencies = []Dependencies{{Path: "node_modules", Lockfile: "package-lock.json"}}
	lockChanged := edit(func(t Tree) { t["package-lock.json"] = blob("new") })
	for name, r := range map[string]Record{"traced": traced, "declared": build(t, declaredReq)} {
		if d := Evaluate(config(t), &r, situation(baseTree())); !d.Skips() {
			t.Errorf("%s: %s %s", name, d.Reason(), d.Path())
		}
		if Evaluate(config(t), &r, situation(lockChanged)).Skips() {
			t.Errorf("%s: a new lockfile skipped", name)
		}
	}
}

func TestRule7RecordsExpireAndPinTheMachine(t *testing.T) {
	r := goodRecord(t)
	c := config(t)
	cases := []struct {
		name   string
		change func(*Situation)
		reason Reason
	}{
		{"last second", func(s *Situation) { s.Now = now.Add(7 * 24 * time.Hour) }, ReasonInputsUnchanged},
		{"expired", func(s *Situation) { s.Now = now.Add(7*24*time.Hour + time.Second) }, ReasonExpired},
		{"from the future", func(s *Situation) { s.Now = now.Add(-time.Second) }, ReasonExpired},
		{"os", func(s *Situation) { s.Platform.OS = "darwin" }, ReasonPlatform},
		{"arch", func(s *Situation) { s.Platform.Arch = "arm64" }, ReasonPlatform},
		{"image", func(s *Situation) { s.Platform.Image = "ubuntu-24.04 2" }, ReasonPlatform},
		{"env value", func(s *Situation) { s.Env = []EnvHash{{"NODE_ENV", "h2"}} }, ReasonEnv},
		{"env missing", func(s *Situation) { s.Env = nil }, ReasonEnv},
	}
	for _, tc := range cases {
		s := situation(baseTree())
		tc.change(&s)
		t.Run(tc.name, func(t *testing.T) { expect(t, Evaluate(c, &r, s), tc.reason) })
	}
}

func TestRule9ShadowIsTheDefault(t *testing.T) {
	c, err := ParseConfig([]byte(`{"schema_version":1}`))
	if err != nil || c.Mode != ModeShadow || *c.SamplePercent != 5 || *c.RecordTTLDays != 7 || c.DefaultBranch != "main" {
		t.Errorf("defaults = %+v, %v", c, err)
	}
}

func TestRule10SomeSkipsRunAnyway(t *testing.T) {
	r := goodRecord(t)
	skip := Evaluate(config(t), &r, situation(baseTree()))
	sampled := 0
	for i := range 1000 {
		if d := Sample(skip, 10, fmt.Sprint(i), "unit"); !d.Skips() {
			sampled++
			if d.Reason() != ReasonSample {
				t.Fatal(d.Reason())
			}
		}
	}
	if sampled < 60 || sampled > 140 {
		t.Errorf("sampled %d of 1000 at 10 %%", sampled)
	}
	if !Sample(skip, 0, "a", "unit").Skips() || Sample(skip, 100, "a", "unit").Skips() {
		t.Error("0 % and 100 % are not honoured")
	}
	if Sample(Run(ReasonNoRecord, ""), 0, "a", "unit").Skips() {
		t.Error("sampling turned a run into a skip")
	}
}

func TestConfigRejects(t *testing.T) {
	for _, bad := range []string{
		``, `{}`, `{"schema_version":2}`, `{"schema_version":1,"mode":"on"}`,
		`{"schema_version":1,"sample_percent":101}`, `{"schema_version":1,"record_ttl_days":-1}`,
		`{"schema_version":1,"jobz":{}}`, `{"schema_version":1} {}`, `{"schema_version":1,"record_ttl_days":0}`,
		`{"schema_version":1,"jobs":{"a":{"traced_steps":-1}}}`, `{"schema_version":1,"jobs":{"../x":{}}}`,
	} {
		if _, err := ParseConfig([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRule3UntrustworthyWorkTreeOrSteps(t *testing.T) {
	modified := request(document(read))
	modified.Modified = []string{"src/a.js"}
	otherEnv := document(read)
	otherEnv.Env = []EnvHash{{"NODE_ENV", "h2"}}
	noImage := request(document(read))
	noImage.Platform.Image = ""
	for name, req := range map[string]RecordRequest{"modified": modified, "env": request(otherEnv), "image": noImage} {
		r := build(t, req)
		if len(r.Issues) == 0 {
			t.Errorf("%s: record is reusable", name)
		}
	}
}

// TestPropertyChangedInputNeverSkips builds random repositories and inputs,
// then changes what one input depends on.
func TestPropertyChangedInputNeverSkips(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	names := []string{"a", "b", "c", "d"}
	randomPath := func() string {
		p := names[random.IntN(len(names))]
		for random.IntN(2) == 0 {
			p += "/" + names[random.IntN(len(names))]
		}
		return p
	}
	// A tree cannot hold a file and a directory of the same name.
	add := func(tree Tree, p string, e Entry) bool {
		for other := range tree {
			if other == p || within(other, []string{p}) || within(p, []string{other}) {
				return false
			}
		}
		tree[p] = e
		return true
	}
	checked := 0
	for range 3000 {
		tree := Tree{ConfigPath: blob("c")}
		for range 1 + random.IntN(8) {
			add(tree, randomPath(), blob(fmt.Sprint(random.IntN(3))))
		}
		index := newIndex(tree)
		o := Observation{randomPath(), []Kind{KindContent, KindExists, KindListing, KindAbsent}[random.IntN(4)]}
		if index.state(o) == "" || (o.Kind == KindListing && index.mode(o.Path) != directory) {
			continue
		}
		req := request(document(o))
		req.Tree, req.ActionSources = tree, nil
		r := build(t, req)
		head := Tree{}
		for k, v := range tree {
			head[k] = v
		}
		mode := index.mode(o.Path)
		switch {
		case o.Kind == KindAbsent:
			if !add(head, o.Path, blob("n")) {
				continue
			}
		case o.Kind == KindListing:
			if !add(head, o.Path+"/zz", blob("n")) {
				continue
			}
		case mode != directory && o.Kind == KindContent:
			head[o.Path] = blob("changed")
		default:
			for k := range head {
				if within(k, []string{o.Path}) {
					delete(head, k)
				}
			}
		}
		checked++
		if d := Evaluate(config(t), &r, situation(head)); d.Skips() {
			t.Fatalf("changing %v in %v still skips", o, tree)
		}
		if d := Evaluate(config(t), &r, situation(tree)); !d.Skips() {
			t.Fatalf("unchanged %v in %v runs: %s %s", o, tree, d.Reason(), d.Path())
		}
	}
	if checked < 500 {
		t.Fatalf("only %d cases checked", checked)
	}
}

// A record the pull request commits itself proves nothing.
func TestRule3CommittedRecordsAreRejected(t *testing.T) {
	for name, tree := range map[string]Tree{
		"the record":        {".skipproof/records/unit.json": blob("x")},
		"a link above it":   {".skipproof": {Mode: "120000", Hash: "x"}},
		"a submodule above": {".skipproof/records": {Mode: "160000", Hash: "x"}},
	} {
		if !committedRecord(tree, "/w", "/w/.skipproof/records/unit.json") {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, path := range []string{"/w/.skipproof/records/unit.json", "/tmp/records/unit.json"} {
		if committedRecord(Tree{"src/a.js": blob("1")}, "/w", path) {
			t.Errorf("%s: rejected", path)
		}
	}
	if !committedRecord(Tree{"records/unit.json": blob("x")}, "/w", "records/unit.json") {
		t.Error("a relative record path was not checked")
	}
}

func TestRule3ModifiedBeforeAnyTracedStepProducedIt(t *testing.T) {
	later := document(Observation{"package-lock.json", KindContent})
	later.Produced = []string{"src/a.js"}
	req := request(document(read), later)
	req.Modified = []string{"src/a.js"}
	if r := build(t, req); len(r.Issues) == 0 {
		t.Error("a file read before the step that rewrote it was trusted")
	}
	stat := request(document(Observation{"src/a.js", KindExists}))
	stat.Modified = []string{"src/a.js"}
	if r := build(t, stat); len(r.Issues) == 0 {
		t.Error("a stat of a modified file was trusted")
	}
	first := document(Observation{"package-lock.json", KindContent})
	first.Produced = []string{"src/a.js"}
	ok := request(first, document(read))
	ok.Modified = []string{"src/a.js"}
	if r := build(t, ok); len(r.Issues) != 0 {
		t.Errorf("issues = %v", r.Issues)
	}
}

// Deleting a file after reading it does not explain where it came from.
func TestRule5ReadThenRemovedIsNotReusable(t *testing.T) {
	d := document(read, Observation{"generated.js", KindContent})
	d.Produced = []string{"generated.js"}
	cleanup := document(read)
	cleanup.Produced = []string{"generated.js"}
	for name, r := range map[string]Record{
		"same step":  build(t, request(d)),
		"later step": build(t, request(document(Observation{"generated.js", KindContent}), cleanup)),
	} {
		if len(r.Issues) == 0 {
			t.Errorf("%s: reusable", name)
		}
	}
}
