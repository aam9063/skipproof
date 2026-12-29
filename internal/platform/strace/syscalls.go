package strace

import (
	"net"
	"regexp"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// processOnly names calls that touch no file, so their loss hides no input.
var processOnly = map[string]bool{
	"exit": true, "exit_group": true, "wait4": true, "waitid": true,
	"clone": true, "clone3": true, "fork": true, "vfork": true,
	"kill": true, "tkill": true, "tgkill": true, "pidfd_open": true, "pidfd_send_signal": true,
	"rt_sigqueueinfo": true, "rt_tgsigqueueinfo": true,
}

// unreadable reports a call strace could not identify, which it prints for a
// thread that died while entering one, as ??? or as a meaningless number.
//
// SAFETY: it is only asked about calls that never returned, from which the
// program read nothing.
func unreadable(name string) bool {
	return name == "???" || strings.HasPrefix(name, "syscall_0x")
}

// unnamedRead reports a lookup, open or exec whose path strace saw as an
// address because the thread died first.
//
// SAFETY: only for calls that never returned, so the program learned nothing.
// Not counting a file an open may have created makes later reads count as
// inputs, and record checks with git that tracked files did not change.
func unnamedRead(call string) bool {
	return unnamedLookup.MatchString(call)
}

var unnamedLookup = regexp.MustCompile(`^((chdir|stat|lstat|access|readlink|execve)\(|` +
	`(newfstatat|statx|faccessat|faccessat2|readlinkat)\([^",]*, )0x[0-9a-f]+[^"]*$` +
	`|^openat\([^",]*, 0x[0-9a-f]+, [^"]*$`)

const readOnlyFlags = `O_RDONLY(\|O_(CLOEXEC|DIRECTORY|NOCTTY|NOFOLLOW|NONBLOCK|LARGEFILE))*`

// namedRead matches a lookup or read-only open whose path is known. It is
// narrower than unnamedLookup: a known path that could be written or executed
// stays flagged.
var namedRead = regexp.MustCompile(`^((stat|lstat|access|readlink)\(` +
	`|(newfstatat|statx|faccessat|faccessat2|readlinkat)\([^",]*, )` + quotedPath +
	`|^openat\([^",]*, ` + quotedPath + `, ` + readOnlyFlags + `$`)

const quotedPath = `"([^"\\]|\\.)*"`

// cwdRelative is the sentinel for calls whose path is relative to the working directory.
const cwdRelative = -1

// pathArg locates a path: the argument holding the directory descriptor, or
// cwdRelative, and the argument holding the name.
type pathArg struct{ dir, name int }

var (
	plain = pathArg{cwdRelative, 0}
	at    = pathArg{0, 1}
)

func (p *parser) path(pid int, c call, a pathArg) (string, bool) {
	name, ok := unquote(c.arg(a.name))
	if !ok {
		return "", false
	}
	if strings.HasPrefix(name, "/") {
		return name, true
	}
	base := ""
	if a.dir != cwdRelative {
		base = descriptor(c.arg(a.dir))
	}
	if base == "" && (a.dir == cwdRelative || strings.HasPrefix(c.arg(a.dir), "AT_FDCWD")) {
		if wd := p.procs[pid]; wd != nil {
			base = wd.path
		}
	}
	if !strings.HasPrefix(base, "/") {
		return "", false
	}
	if name == "" {
		return base, true
	}
	// No cleaning: ".." must be applied after symbolic links are resolved.
	return strings.TrimSuffix(base, "/") + "/" + name, true
}

// descriptor returns the annotation of an argument such as `3</tmp>`.
func descriptor(arg string) string {
	if i := strings.IndexByte(arg, '<'); i >= 0 {
		return annotation(arg[i:])
	}
	return ""
}

func missing(c call) bool { return c.errno == "ENOENT" || c.errno == "ENOTDIR" }

func (p *parser) emit(e core.Event) { p.events = append(p.events, e) }

// lookup emits what a failed or read-only call reveals about one path.
func (p *parser) lookup(c call, path string, success core.Op, noFollow bool) {
	op := success
	if c.failed() {
		op = core.OpStat
		if missing(c) {
			op = core.OpMissing
		}
	}
	// Readlink and remove never follow, so the flag would add nothing.
	p.emit(core.Event{Op: op, Path: path, NoFollow: noFollow && op != core.OpReadLink && op != core.OpRemove})
}

// emptyName reports a lookup of "", which fails without naming any file.
func emptyName(c call) bool {
	return c.errno == "ENOENT" && (c.arg(0) == `""` || c.arg(1) == `""`)
}

func (p *parser) call(pid int, c call) {
	if processOnly[c.name] || c.ret == "?" || emptyName(c) {
		return
	}
	switch c.name {
	case "open":
		p.open(pid, c, plain, c.arg(1))
	case "openat":
		p.open(pid, c, at, c.arg(2))
	case "openat2":
		p.open(pid, c, at, c.arg(2))
	case "creat":
		p.open(pid, c, plain, "O_WRONLY|O_CREAT|O_TRUNC")
	case "stat", "stat64", "access", "statfs", "statfs64":
		p.simple(pid, c, plain, core.OpStat, false)
	case "lstat", "lstat64":
		p.simple(pid, c, plain, core.OpStat, true)
	case "newfstatat", "fstatat64", "statx", "faccessat", "faccessat2":
		p.statAt(pid, c)
	case "inotify_add_watch":
		p.simple(pid, c, pathArg{cwdRelative, 1}, core.OpStat, false)
	case "getxattr", "listxattr":
		p.simple(pid, c, plain, core.OpStat, false)
	case "lgetxattr", "llistxattr":
		p.simple(pid, c, plain, core.OpStat, true)
	case "readlink", "readlinkat":
		a := plain
		if c.name == "readlinkat" {
			a = at
		}
		p.simple(pid, c, a, core.OpReadLink, true)
	case "execve":
		p.simple(pid, c, plain, core.OpRead, false)
	case "execveat":
		p.simple(pid, c, at, core.OpRead, false)
	case "chmod", "chown", "truncate", "utime", "utimes", "setxattr", "removexattr":
		p.simple(pid, c, plain, core.OpModify, false)
	case "lchown", "lsetxattr", "lremovexattr":
		p.simple(pid, c, plain, core.OpModify, true)
	case "fchmodat", "fchmodat2", "fchownat", "futimesat":
		p.simple(pid, c, at, core.OpModify, false)
	case "utimensat":
		if c.arg(1) != "NULL" {
			p.simple(pid, c, at, core.OpModify, false)
		}
	case "chdir":
		p.chdir(pid, c)
	case "fchdir":
		if wd := p.procs[pid]; wd != nil && !c.failed() {
			wd.path = descriptor(c.arg(0))
		}
	case "getcwd":
	case "getdents", "getdents64":
		if dir := descriptor(c.arg(0)); !c.failed() && strings.HasPrefix(dir, "/") {
			p.emit(core.Event{Op: core.OpList, Path: dir})
		}
	case "unlink", "rmdir":
		p.remove(pid, c, plain)
	case "unlinkat":
		p.remove(pid, c, at)
	case "mkdir", "mknod":
		p.create(pid, c, plain)
	case "mkdirat", "mknodat":
		p.create(pid, c, at)
	case "symlink":
		p.create(pid, c, pathArg{cwdRelative, 1})
	case "symlinkat":
		p.create(pid, c, pathArg{1, 2})
	case "rename":
		p.pair(pid, c, plain, pathArg{cwdRelative, 1}, core.OpRename)
	case "renameat", "renameat2":
		if strings.Contains(c.arg(4), "RENAME_EXCHANGE") {
			p.issue(core.IssueUnhandled, "RENAME_EXCHANGE")
			return
		}
		p.pair(pid, c, at, pathArg{2, 3}, core.OpRename)
	case "link":
		p.pair(pid, c, plain, pathArg{cwdRelative, 1}, core.OpCreate)
	case "linkat":
		p.pair(pid, c, at, pathArg{2, 3}, core.OpCreate)
	case "connect", "bind", "getsockname", "sendto", "sendmsg", "sendmmsg":
		p.socket(pid, c)
	case "io_uring_setup":
		if !c.failed() {
			p.issue(core.IssueIOUring, "")
		}
	case "ptrace":
		p.issue(core.IssuePtrace, "")
	case "open_by_handle_at", "name_to_handle_at":
		p.issue(core.IssueFileHandle, c.name)
	default:
		p.issue(core.IssueUnhandled, c.name)
	}
}

func (p *parser) simple(pid int, c call, a pathArg, success core.Op, noFollow bool) {
	path, ok := p.path(pid, c, a)
	if !ok {
		p.issue(core.IssueUnparsed, c.name)
		return
	}
	p.lookup(c, path, success, noFollow)
}

func (p *parser) statAt(pid int, c call) {
	// SAFETY: with no path and no buffer the call can only fail; Rust uses it
	// to ask whether statx exists, so it looks nothing up.
	if c.errno == "EFAULT" && c.arg(1) == "NULL" {
		return
	}
	// An empty name refers to the descriptor itself, which may not be a file.
	if c.arg(1) == `""` && !strings.HasPrefix(c.arg(0), "AT_FDCWD") && !strings.HasPrefix(descriptor(c.arg(0)), "/") {
		return
	}
	noFollow := strings.Contains(strings.Join(c.args, " "), "AT_SYMLINK_NOFOLLOW")
	p.simple(pid, c, at, core.OpStat, noFollow)
}

func (p *parser) open(pid int, c call, a pathArg, flags string) {
	path, ok := p.path(pid, c, a)
	if !ok {
		p.issue(core.IssueUnparsed, c.name)
		return
	}
	has := func(flag string) bool { return strings.Contains(flags, flag) }
	if c.failed() {
		if c.errno == "ELOOP" {
			p.emit(core.Event{Op: core.OpReadLink, Path: path})
			return
		}
		p.lookup(c, path, core.OpStat, has("O_NOFOLLOW"))
		return
	}
	event := core.Event{Op: core.OpRead, Path: path}
	switch {
	case has("O_TMPFILE"):
		return
	case has("O_PATH") || has("O_DIRECTORY"):
		event.Op = core.OpStat
		event.NoFollow = has("O_NOFOLLOW")
	case has("O_CREAT") && has("O_EXCL"):
		event.Op, event.Exclusive = core.OpCreate, true
	case has("O_TRUNC"):
		event.Op = core.OpCreate
	case has("O_WRONLY") || has("O_RDWR") || has("O_CREAT"):
		event.Op = core.OpModify
	}
	p.emit(event)
	// The descriptor shows where the kernel ended up, even if links change later.
	if strings.HasPrefix(c.annotation, "/") {
		p.emit(core.Event{Op: event.Op, Path: c.annotation})
	}
}

func (p *parser) chdir(pid int, c call) {
	path, ok := p.path(pid, c, plain)
	if !ok {
		p.issue(core.IssueUnparsed, c.name)
		return
	}
	p.lookup(c, path, core.OpStat, false)
	if wd := p.procs[pid]; wd != nil && !c.failed() {
		wd.path = path
	}
}

func (p *parser) remove(pid int, c call, a pathArg) {
	p.simple(pid, c, a, core.OpRemove, true)
}

func (p *parser) create(pid int, c call, a pathArg) {
	path, ok := p.path(pid, c, a)
	if !ok {
		p.issue(core.IssueUnparsed, c.name)
		return
	}
	if c.failed() {
		p.lookup(c, path, core.OpStat, true)
		return
	}
	p.emit(core.Event{Op: core.OpCreate, Path: path, Exclusive: true})
}

// pair handles rename and hard link, which name a source and a destination.
func (p *parser) pair(pid int, c call, from, to pathArg, op core.Op) {
	source, okSource := p.path(pid, c, from)
	target, okTarget := p.path(pid, c, to)
	switch {
	case !okSource || !okTarget:
		p.issue(core.IssueUnparsed, c.name)
	case c.failed():
		p.lookup(c, source, core.OpStat, true)
		p.lookup(c, target, core.OpStat, true)
	case op == core.OpRename:
		p.emit(core.Event{Op: core.OpRename, Path: source, To: target})
	default:
		p.emit(core.Event{Op: core.OpRead, Path: source})
		p.emit(core.Event{Op: core.OpCreate, Path: target, Exclusive: true})
	}
}

func (p *parser) socket(pid int, c call) {
	op := map[string]core.Op{"bind": core.OpBind, "getsockname": core.OpSockName}[c.name]
	if op == 0 {
		op = core.OpConnect
	}
	succeeded := !c.failed() || c.errno == "EINPROGRESS"
	if op != core.OpConnect && !succeeded {
		return
	}
	inode := strings.TrimSuffix(strings.TrimPrefix(descriptor(c.arg(0)), "socket:["), "]")
	all := strings.Join(c.args, ", ")
	for {
		start := strings.Index(all, "{sa_family=")
		if start < 0 {
			return
		}
		all = all[start+len("{sa_family="):]
		address, known := socketAddress(all)
		// A relative socket name means a different socket in another directory.
		if name, ok := strings.CutPrefix(address, "unix:"); ok && !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "@") {
			wd := p.procs[pid]
			if wd == nil {
				p.issue(core.IssueUnhandled, c.name+" "+address)
				continue
			}
			address = "unix:" + strings.TrimSuffix(wd.path, "/") + "/" + name
		}
		switch {
		case !known:
			p.issue(core.IssueUnhandled, c.name+" "+all[:strings.IndexAny(all+",", ",}")])
		case address != "":
			p.emit(core.Event{Op: op, Address: address, Socket: inode, Succeeded: op == core.OpConnect && succeeded})
		}
	}
}

// socketAddress reads one address printed after "{sa_family=". An empty address
// with known set reaches nothing outside the process.
func socketAddress(s string) (address string, known bool) {
	between := func(open, end string) string {
		_, rest, ok := strings.Cut(s, open)
		if !ok {
			return ""
		}
		value, _, _ := strings.Cut(rest, end)
		return value
	}
	switch {
	case strings.HasPrefix(s, "AF_INET6"):
		return net.JoinHostPort(between(`inet_pton(AF_INET6, "`, `"`), between("sin6_port=htons(", ")")), true
	case strings.HasPrefix(s, "AF_INET"):
		return net.JoinHostPort(between(`inet_addr("`, `"`), between("sin_port=htons(", ")")), true
	case strings.HasPrefix(s, "AF_UNIX"), strings.HasPrefix(s, "AF_LOCAL"):
		rest, ok := strings.CutPrefix(s[strings.IndexAny(s+",", ",}"):], ", sun_path=")
		if !ok {
			return "", true
		}
		abstract := strings.HasPrefix(rest, "@")
		rest = strings.TrimPrefix(rest, "@")
		for i := 1; i < len(rest); i++ {
			switch rest[i] {
			case '\\':
				i++
			case '"':
				name := unescape(rest[1:i])
				if abstract {
					name = "@" + name
				}
				return "unix:" + name, true
			}
		}
		return "", false
	case strings.HasPrefix(s, "AF_UNSPEC"), strings.HasPrefix(s, "AF_NETLINK"):
		return "", true
	}
	return "", false
}
