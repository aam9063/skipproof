package core

import (
	"slices"
	"testing"
)

type fakeFS struct {
	links map[string]string
	files map[string]bool
}

func (f fakeFS) Readlink(p string) (string, bool) { t, ok := f.links[p]; return t, ok }
func (f fakeFS) IsFile(p string) bool             { return f.files[p] }

func ev(op Op, path string) Event { return Event{Op: op, Path: path} }

func TestReduceFiles(t *testing.T) {
	cases := []struct {
		name   string
		fs     fakeFS
		events []Event
		want   []Observation
		issues []string
	}{
		{name: "read, stat, list, missing", events: []Event{ev(OpRead, "/w/a"), ev(OpStat, "/w/b"), ev(OpList, "/w/d"), ev(OpMissing, "/w/n")},
			want: []Observation{{"a", KindContent}, {"b", KindExists}, {"d", KindListing}, {"n", KindAbsent}}},
		{name: "root listing", events: []Event{ev(OpList, "/w")}, want: []Observation{{".", KindListing}}},
		{name: "outside the work tree", events: []Event{ev(OpRead, "/usr/lib/x"), ev(OpRead, "/wx/a")}},
		{name: "dot dot", events: []Event{ev(OpRead, "/w/d/../a")}, want: []Observation{{"a", KindContent}}},
		{name: "symlinked file", fs: fakeFS{links: map[string]string{"/w/l": "s/f"}}, events: []Event{ev(OpRead, "/w/l")},
			want: []Observation{{"l", KindContent}, {"s/f", KindContent}}},
		{name: "symlinked directory then dot dot", fs: fakeFS{links: map[string]string{"/w/l": "/w/s/t"}}, events: []Event{ev(OpRead, "/w/l/../f")},
			want: []Observation{{"l", KindContent}, {"s/f", KindContent}}},
		{name: "outside link into the tree", fs: fakeFS{links: map[string]string{"/tmp/l": "/w/a"}}, events: []Event{ev(OpRead, "/tmp/l")},
			want: []Observation{{"a", KindContent}}},
		{name: "lstat does not follow the last link", fs: fakeFS{links: map[string]string{"/w/l": "a"}}, events: []Event{ev(OpReadLink, "/w/l")},
			want: []Observation{{"l", KindContent}}},
		{name: "link loop", fs: fakeFS{links: map[string]string{"/w/l": "l"}}, events: []Event{ev(OpRead, "/w/l")},
			want: []Observation{{"l", KindContent}}, issues: []string{IssueSymlinkLoop}},
		{name: "created then read", events: []Event{ev(OpCreate, "/w/o"), ev(OpRead, "/w/o"), ev(OpStat, "/w/o")}},
		{name: "read then overwritten", events: []Event{ev(OpRead, "/w/a"), ev(OpCreate, "/w/a"), ev(OpRead, "/w/a")},
			want: []Observation{{"a", KindContent}}},
		{name: "append keeps previous content", events: []Event{ev(OpModify, "/w/a")}, want: []Observation{{"a", KindContent}}},
		{name: "exclusive create needs the path to be free", events: []Event{{Op: OpCreate, Path: "/w/out", Exclusive: true}},
			want: []Observation{{"out", KindAbsent}}},
		{name: "inside a created directory", events: []Event{ev(OpCreate, "/w/out"), ev(OpMissing, "/w/out/x"), ev(OpRead, "/w/out/y")}},
		{name: "removed then looked up", events: []Event{ev(OpRemove, "/w/a"), ev(OpMissing, "/w/a")},
			want: []Observation{{"a", KindExists}}},
		{name: "renamed file", fs: fakeFS{files: map[string]bool{"/w/b": true}}, events: []Event{{Op: OpRename, Path: "/w/a", To: "/w/b"}, ev(OpRead, "/w/b"), ev(OpMissing, "/w/a")},
			want: []Observation{{"a", KindContent}}},
		{name: "renamed and the destination is gone", events: []Event{{Op: OpRename, Path: "/w/d", To: "/w/e"}, ev(OpRead, "/w/e/f"), ev(OpRemove, "/w/e/f")},
			want: []Observation{{"d", KindContent}}, issues: []string{IssueRenamedDir}},
		{name: "read under a renamed directory later replaced by a file", fs: fakeFS{files: map[string]bool{"/w/e": true}},
			events: []Event{{Op: OpRename, Path: "/w/d", To: "/w/e"}, ev(OpRead, "/w/e/f"), ev(OpRemove, "/w/e/f")},
			want:   []Observation{{"d", KindContent}}, issues: []string{IssueRenamedDir}},
		{name: "renamed pre-existing directory", events: []Event{{Op: OpRename, Path: "/w/d", To: "/w/e"}},
			want: []Observation{{"d", KindContent}}, issues: []string{IssueRenamedDir}},
		{name: "issue events pass through", events: []Event{{Op: OpIssue, Issue: Issue{Code: IssuePtrace}}}, issues: []string{IssuePtrace}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Reduce(tc.events, "/w", tc.fs)
			if !slices.Equal(got.Observations, tc.want) {
				t.Errorf("observations = %v, want %v", got.Observations, tc.want)
			}
			if codes := issueCodes(got.Issues); !slices.Equal(codes, tc.issues) {
				t.Errorf("issues = %v, want %v", codes, tc.issues)
			}
		})
	}
}

func issueCodes(issues []Issue) []string {
	var codes []string
	for _, i := range issues {
		codes = append(codes, i.Code)
	}
	return codes
}

func TestReduceNetwork(t *testing.T) {
	connect := func(addr string) Event { return Event{Op: OpConnect, Address: addr, Succeeded: true} }
	refused := func(addr string) Event { return Event{Op: OpConnect, Address: addr} }
	cases := []struct {
		name   string
		events []Event
		issues []string
	}{
		{"external", []Event{connect("93.184.216.34:443")}, []string{IssueExternalNetwork}},
		{"external ipv6", []Event{refused("[2606:2800::1]:443")}, []string{IssueExternalNetwork}},
		{"port zero is only address sorting", []Event{connect("93.184.216.34:0")}, nil},
		{"local service", []Event{connect("127.0.0.1:5432")}, []string{IssueLocalService}},
		{"unspecified address is local", []Event{connect("0.0.0.0:5432")}, []string{IssueLocalService}},
		{"mapped loopback", []Event{connect("[::ffff:127.0.0.1]:80")}, []string{IssueLocalService}},
		{"port the job bound", []Event{{Op: OpBind, Socket: "1", Address: "127.0.0.1:8080"}, connect("127.0.0.1:8080")}, nil},
		{"ephemeral port learned by getsockname", []Event{{Op: OpBind, Socket: "1", Address: "127.0.0.1:0"}, {Op: OpSockName, Socket: "1", Address: "127.0.0.1:4000"}, connect("[::1]:4000")}, nil},
		{"getsockname of an unbound socket owns nothing", []Event{{Op: OpSockName, Socket: "2", Address: "127.0.0.1:4000"}, connect("127.0.0.1:4000")}, []string{IssueLocalService}},
		{"foreign unix socket", []Event{connect("unix:/var/run/docker.sock")}, []string{IssueUnixSocket}},
		{"missing unix socket", []Event{refused("unix:/var/run/nscd/socket")}, nil},
		{"unix socket the job bound", []Event{{Op: OpBind, Socket: "1", Address: "unix:/tmp/s"}, connect("unix:/tmp/s")}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if codes := issueCodes(Reduce(tc.events, "/w", fakeFS{}).Issues); !slices.Equal(codes, tc.issues) {
				t.Errorf("issues = %v, want %v", codes, tc.issues)
			}
		})
	}
}
