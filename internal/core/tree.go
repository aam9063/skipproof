package core

import (
	"path"
	"strings"
)

// Entry is a tracked file, symbolic link or submodule of a commit.
type Entry struct {
	Mode string
	Hash string
	Size string // bytes of a file or link, as git reports it
}

// Tree maps the tracked paths of a commit to their entries. Directories are
// implied by the paths below them.
type Tree map[string]Entry

// Change is a recorded input that is not proven unchanged.
type Change struct {
	Path   string `json:"path"`
	Kind   Kind   `json:"kind"`
	Reason string `json:"reason"`
}

// Change reasons. They are stable.
const (
	ReasonContent   = "content-changed"
	ReasonType      = "type-changed"
	ReasonListing   = "listing-changed"
	ReasonCreated   = "path-created"
	ReasonUntracked = "untracked-input"
	ReasonUnknown   = "unknown-kind"
	ReasonNotAbsent = "tracked-but-seen-absent"
)

const directory = "dir"

type index struct {
	tree     Tree
	children map[string]map[string]string // directory -> name -> mode or directory
}

func newIndex(t Tree) index {
	ix := index{tree: t, children: map[string]map[string]string{".": {}}}
	for p, e := range t {
		mode := e.Mode
		for p != "." {
			parent := path.Dir(p)
			if ix.children[parent] == nil {
				ix.children[parent] = map[string]string{}
			}
			ix.children[parent][path.Base(p)] = mode
			p, mode = parent, directory
		}
	}
	return ix
}

// mode returns the mode of p, directory, or "" when p is not in the commit.
func (ix index) mode(p string) string {
	if _, ok := ix.children[p]; ok {
		return directory
	}
	return ix.tree[p].Mode
}

// Diff returns the observations that may differ between base, where they were
// recorded, and head. An empty result means every input is proven unchanged.
func Diff(observations []Observation, base, head Tree) []Change {
	b, h := newIndex(base), newIndex(head)
	var changes []Change
	for _, o := range observations {
		if reason := compare(o, b, h); reason != "" {
			changes = append(changes, Change{Path: o.Path, Kind: o.Kind, Reason: reason})
		}
	}
	return changes
}

func compare(o Observation, base, head index) string {
	inGitDir := o.Path == ".git" || strings.HasPrefix(o.Path, ".git/")
	if inGitDir && (o.Kind == KindExists || o.Kind == KindAbsent) {
		return "" // the git directory is part of any checkout
	}
	was, is := base.mode(o.Path), head.mode(o.Path)
	switch o.Kind {
	case KindAbsent:
		switch {
		case was != "":
			return ReasonNotAbsent
		case is != "" || reroutedAbove(o.Path, base, head):
			return ReasonCreated
		}
	case KindExists, KindContent, KindListing:
		switch {
		case was == "":
			return ReasonUntracked
		case was != is:
			return ReasonType
		case o.Kind == KindContent && was != directory && base.tree[o.Path].Hash != head.tree[o.Path].Hash:
			return ReasonContent
		// A stat shows the size, so a test on it can change the outcome.
		case o.Kind == KindExists && base.tree[o.Path].Size != head.tree[o.Path].Size:
			return ReasonContent
		case o.Kind == KindListing && (base.tree[o.Path].Hash != head.tree[o.Path].Hash || !sameChildren(base.children[o.Path], head.children[o.Path])):
			return ReasonListing
		}
	default:
		return ReasonUnknown
	}
	return ""
}

// reroutedAbove reports an ancestor of p that is a link or submodule in head
// and was not the same one in base, so looking p up may now find something.
func reroutedAbove(p string, base, head index) bool {
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		if e, ok := head.tree[d]; ok && e != base.tree[d] {
			return true
		}
	}
	return false
}

func sameChildren(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for name, mode := range a {
		if b[name] != mode {
			return false
		}
	}
	return true
}
