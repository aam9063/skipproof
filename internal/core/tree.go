package core

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"slices"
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
	ReasonDifferent = "changed"
	ReasonUntracked = "untracked-input"
	ReasonUnknown   = "unknown-kind"
	ReasonNotAbsent = "tracked-but-seen-absent"
)

// ModeSubmodule is the git mode of a submodule.
const ModeSubmodule = "160000"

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
// made, and head. An empty result means every input is proven unchanged.
func Diff(observations []Observation, base, head Tree) []Change {
	b, h := newIndex(base), newIndex(head)
	var changes []Change
	for _, o := range observations {
		if isGitMetadata(o) {
			continue
		}
		var reason string
		switch was, is := b.state(o), h.state(o); {
		case o.Kind != KindContent && o.Kind != KindExists && o.Kind != KindListing && o.Kind != KindAbsent:
			reason = ReasonUnknown
		case was == "" && o.Kind == KindAbsent:
			reason = ReasonNotAbsent
		case was == "":
			reason = ReasonUntracked
		case was != is:
			reason = ReasonDifferent
		}
		if reason != "" {
			changes = append(changes, Change{Path: o.Path, Kind: o.Kind, Reason: reason})
		}
	}
	return changes
}

// isGitMetadata reports a lookup of the git directory, which is part of any
// checkout and tracked by no commit.
func isGitMetadata(o Observation) bool {
	inside := o.Path == ".git" || strings.HasPrefix(o.Path, ".git/")
	return inside && (o.Kind == KindExists || o.Kind == KindAbsent)
}

// state summarises everything an observation depends on. It is empty when the
// commit cannot prove it: a path it does not track, or one it tracks although
// it was seen absent.
func (ix index) state(o Observation) string {
	mode := ix.mode(o.Path)
	switch {
	case o.Kind == KindAbsent:
		if mode == "" {
			return "absent" + ix.reroutes(o.Path)
		}
	case mode == "":
	case mode == directory && (o.Kind == KindExists || o.Kind == KindContent):
		return mode
	case o.Kind == KindExists:
		// A stat shows the size, so a test on it can change the outcome.
		return mode + " size:" + ix.tree[o.Path].Size
	case o.Kind == KindContent:
		return mode + ":" + ix.tree[o.Path].Hash
	case o.Kind == KindListing:
		// The hash is that of a submodule, which has no children here.
		return listing(mode+" "+ix.tree[o.Path].Hash, ix.children[o.Path])
	}
	return ""
}

// reroutes describes the links and submodules above p. A new or changed one can
// make looking p up find something.
func (ix index) reroutes(p string) string {
	var s strings.Builder
	for d := path.Dir(p); d != "."; d = path.Dir(d) {
		if e, ok := ix.tree[d]; ok {
			s.WriteString(" " + d + " " + e.Mode + " " + e.Hash)
		}
	}
	return s.String()
}

func listing(mode string, children map[string]string) string {
	names := make([]string, 0, len(children))
	for name, m := range children {
		names = append(names, m+" "+name)
	}
	slices.Sort(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\x00")))
	return mode + " list:" + hex.EncodeToString(sum[:])
}
