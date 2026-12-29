package core

import (
	"cmp"
	"net/netip"
	"path"
	"slices"
	"strings"
)

// FileSystem is what reduction needs to know about the traced machine.
type FileSystem interface {
	// Readlink returns the target of path when path is a symbolic link.
	Readlink(path string) (string, bool)
	// IsFile reports whether path exists and is not a directory.
	IsFile(path string) bool
}

// Trace is the reduced result of a traced command.
type Trace struct {
	Observations []Observation
	Produced     []string // paths the run created, renamed or removed
	Issues       []Issue
}

type reducer struct {
	root   string
	fs     FileSystem
	owned  map[string]bool   // paths whose state the run itself produced
	moved  map[string]string // both names of a rename -> the path it moved
	seen   map[Observation]bool
	issues map[Issue]bool

	boundSockets map[string]bool
	ownedPorts   map[uint16]bool
	ownedUnix    map[string]bool
	connects     []Event
}

// Reduce turns trace events into the inputs of the job rooted at root, which
// must be an absolute path without symbolic links.
func Reduce(events []Event, root string, fs FileSystem) Trace {
	r := &reducer{
		root: root, fs: fs,
		owned: map[string]bool{}, moved: map[string]string{}, seen: map[Observation]bool{}, issues: map[Issue]bool{},
		boundSockets: map[string]bool{}, ownedPorts: map[uint16]bool{}, ownedUnix: map[string]bool{},
	}
	for _, e := range events {
		r.apply(e)
	}
	// Ownership is only complete once every event has been seen.
	for _, e := range r.connects {
		r.connect(e)
	}
	return r.result()
}

func (r *reducer) apply(e Event) {
	switch e.Op {
	case OpRead:
		r.observe(r.resolve(e.Path, !e.NoFollow), KindContent)
	case OpStat:
		r.observe(r.resolve(e.Path, !e.NoFollow), KindExists)
	case OpList:
		r.observe(r.resolve(e.Path, true), KindListing)
	case OpMissing:
		r.observe(r.resolve(e.Path, !e.NoFollow), KindAbsent)
	case OpReadLink:
		r.observe(r.resolve(e.Path, false), KindContent)
	case OpModify:
		r.observe(r.resolve(e.Path, !e.NoFollow), KindContent)
	case OpCreate:
		p := r.resolve(e.Path, !e.NoFollow && !e.Exclusive)
		if e.Exclusive {
			r.observe(p, KindAbsent)
		}
		r.owned[p] = true
	case OpRemove:
		p := r.resolve(e.Path, false)
		r.observe(p, KindExists)
		r.owned[p] = true
	case OpRename:
		r.rename(e)
	case OpConnect:
		r.connects = append(r.connects, e)
	case OpBind:
		r.bind(e)
	case OpSockName:
		if addr, err := netip.ParseAddrPort(e.Address); err == nil && r.boundSockets[e.Socket] && addr.Port() != 0 {
			r.ownedPorts[addr.Port()] = true
		}
	case OpIssue:
		r.issues[e.Issue] = true
	default:
		r.issues[Issue{Code: IssueUnparsed, Detail: "unknown operation"}] = true
	}
}

func (r *reducer) rename(e Event) {
	from, to := r.resolve(e.Path, false), r.resolve(e.To, false)
	if !r.isOwned(from) {
		r.observe(from, KindContent)
		// SAFETY: reads below a renamed directory would be lost, so anything not
		// proven to be a file, or looked into afterwards, counts as one.
		r.moved[from], r.moved[to] = e.Path, e.Path
		if !r.fs.IsFile(to) {
			r.issues[Issue{Code: IssueRenamedDir, Detail: e.Path}] = true
		}
	}
	r.owned[from] = true
	r.owned[to] = true
}

func (r *reducer) isOwned(p string) bool {
	for {
		if r.owned[p] {
			return true
		}
		if p == "/" || p == "." {
			return false
		}
		p = path.Dir(p)
	}
}

func (r *reducer) observe(p string, kind Kind) {
	for name, source := range r.moved {
		if strings.HasPrefix(p, name+"/") {
			r.issues[Issue{Code: IssueRenamedDir, Detail: source}] = true
		}
	}
	if r.isOwned(p) {
		return
	}
	if rel, inside := r.relative(p); inside {
		r.seen[Observation{Path: rel, Kind: kind}] = true
	}
}

// relative returns p relative to the work tree, when it is inside it.
func (r *reducer) relative(p string) (string, bool) {
	if p == r.root {
		return ".", true
	}
	return strings.CutPrefix(p, strings.TrimSuffix(r.root, "/")+"/")
}

// resolve follows symbolic links the way the kernel does, recording each link
// traversed as a content input.
func (r *reducer) resolve(p string, followLast bool) string {
	const maxLinks = 40
	current := "/"
	rest := strings.Split(p, "/")
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			current = path.Dir(current)
			continue
		}
		next := path.Join(current, part)
		target, isLink := r.fs.Readlink(next)
		if !isLink || (len(rest) == 0 && !followLast) {
			current = next
			continue
		}
		r.observe(next, KindContent)
		if links++; links > maxLinks {
			r.issues[Issue{Code: IssueSymlinkLoop, Detail: p}] = true
			return next
		}
		if path.IsAbs(target) {
			current = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
	}
	return current
}

func (r *reducer) bind(e Event) {
	if unix, ok := strings.CutPrefix(e.Address, "unix:"); ok {
		r.ownedUnix[unix] = true
		return
	}
	addr, err := netip.ParseAddrPort(e.Address)
	if err != nil {
		r.issues[Issue{Code: IssueUnparsed, Detail: "bind " + e.Address}] = true
		return
	}
	r.boundSockets[e.Socket] = true
	if addr.Port() != 0 {
		r.ownedPorts[addr.Port()] = true
	}
}

func (r *reducer) connect(e Event) {
	if unix, ok := strings.CutPrefix(e.Address, "unix:"); ok {
		if e.Succeeded && !r.ownedUnix[unix] {
			r.issues[Issue{Code: IssueUnixSocket, Detail: unix}] = true
		}
		return
	}
	addr, err := netip.ParseAddrPort(e.Address)
	if err != nil {
		r.issues[Issue{Code: IssueUnparsed, Detail: "connect " + e.Address}] = true
		return
	}
	// Nothing listens on port 0: resolvers connect to it only to sort addresses.
	if addr.Port() == 0 {
		return
	}
	ip := addr.Addr().Unmap()
	switch {
	case !ip.IsLoopback() && !ip.IsUnspecified():
		r.issues[Issue{Code: IssueExternalNetwork, Detail: e.Address}] = true
	case !r.ownedPorts[addr.Port()]:
		r.issues[Issue{Code: IssueLocalService, Detail: e.Address}] = true
	}
}

func (r *reducer) result() Trace {
	var t Trace
	for p := range r.owned {
		if rel, inside := r.relative(p); inside {
			t.Produced = append(t.Produced, rel)
		}
	}
	slices.Sort(t.Produced)
	for o := range r.seen {
		t.Observations = append(t.Observations, o)
	}
	slices.SortFunc(t.Observations, func(a, b Observation) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Kind, b.Kind))
	})
	for i := range r.issues {
		t.Issues = append(t.Issues, i)
	}
	slices.SortFunc(t.Issues, func(a, b Issue) int {
		return cmp.Or(cmp.Compare(a.Code, b.Code), cmp.Compare(a.Detail, b.Detail))
	})
	return t
}
