package strace

import (
	"slices"
	"strings"
	"testing"

	"github.com/aam9063/skipproof/internal/core"
)

func parse(t *testing.T, lines ...string) []core.Event {
	t.Helper()
	trace := strings.Join(append(lines, "10 +++ exited with 0 +++"), "\n") + "\n"
	events, err := Parse(strings.NewReader(trace), "/w")
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func show(e core.Event) string {
	s := map[core.Op]string{
		core.OpRead: "read", core.OpStat: "stat", core.OpList: "list", core.OpMissing: "missing",
		core.OpReadLink: "readlink", core.OpCreate: "create", core.OpModify: "modify", core.OpRemove: "remove",
		core.OpRename: "rename", core.OpConnect: "connect", core.OpBind: "bind", core.OpSockName: "sockname",
		core.OpIssue: "issue",
	}[e.Op]
	for _, part := range []string{e.Path, e.To, e.Address, e.Socket, e.Issue.Code} {
		if part != "" {
			s += " " + part
		}
	}
	if e.NoFollow {
		s += " nofollow"
	}
	if e.Exclusive {
		s += " exclusive"
	}
	if e.Succeeded {
		s += " ok"
	}
	return s
}

func TestParse(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"open for reading adds the resolved path",
			[]string{`10 openat(AT_FDCWD</w>, "l", O_RDONLY|O_CLOEXEC) = 3</w/f>`},
			[]string{"read /w/l", "read /w/f"}},
		{"descriptor-relative path",
			[]string{`10 openat(4</w/d>, "../a", O_RDONLY) = -1 ENOENT (No such file or directory)`},
			[]string{"missing /w/d/../a"}},
		{"escaped names",
			[]string{`10 openat(AT_FDCWD</w>, "we ird<>\"q\303\251", O_RDONLY) = 3</w/we ird\74\76\"q\303\251>`},
			[]string{"read /w/we ird<>\"qé", "read /w/we ird<>\"qé"}},
		{"create, truncate, append",
			[]string{
				`10 openat(AT_FDCWD</w>, "n", O_WRONLY|O_CREAT|O_EXCL, 0666) = 3</w/n>`,
				`10 openat(AT_FDCWD</w>, "t", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 3</w/t>`,
				`10 openat(AT_FDCWD</w>, "a", O_WRONLY|O_APPEND) = 3</w/a>`,
			},
			[]string{"create /w/n exclusive", "create /w/n", "create /w/t", "create /w/t", "modify /w/a", "modify /w/a"}},
		{"stat family",
			[]string{
				`10 newfstatat(AT_FDCWD</w>, "a", {st_mode=S_IFREG|0644, st_size=2, ...}, AT_SYMLINK_NOFOLLOW) = 0`,
				`10 access("nope", F_OK)              = -1 ENOENT (No such file or directory)`,
				`10 statx(3</w/a>, "", AT_STATX_SYNC_AS_STAT|AT_EMPTY_PATH, STATX_ALL, {stx_mask=STATX_ALL, ...}) = 0`,
				`10 newfstatat(1<pipe:[5]>, "", {st_mode=S_IFIFO|0600, ...}, AT_EMPTY_PATH) = 0`,
				`10 readlink("l", ""..., 4095) = 1`,
			},
			[]string{"stat /w/a nofollow", "missing /w/nope", "stat /w/a", "readlink /w/l"}},
		{"an empty name looks up nothing",
			[]string{
				`10 newfstatat(AT_FDCWD</w>, "", 0x1e1c, 0) = -1 ENOENT (No such file or directory)`,
				`10 access("", F_OK) = -1 ENOENT (No such file or directory)`,
			}, nil},
		{"listing",
			[]string{`10 getdents64(17</w/d>, 0x2f9e9410 /* 2 entries */, 32768) = 48`},
			[]string{"list /w/d"}},
		{"rename, unlink, mkdir, symlink",
			[]string{
				`10 rename("a", "b") = 0`,
				`10 renameat2(AT_FDCWD</w>, "c", 5</w/d>, "e", RENAME_NOREPLACE) = 0`,
				`10 unlinkat(AT_FDCWD</w>, "o", 0) = 0`,
				`10 mkdir("out", 0777) = 0`,
				`10 symlinkat("a", AT_FDCWD</w>, "l") = 0`,
			},
			[]string{"rename /w/a /w/b", "rename /w/c /w/d/e", "remove /w/o", "create /w/out exclusive", "create /w/l exclusive"}},
		{"unfinished calls are joined",
			[]string{
				`10 openat(AT_FDCWD</w>, "a", O_RDONLY <unfinished ...>`,
				`11 +++ exited with 0 +++`,
				`10 <... openat resumed>) = 3</w/a>`,
			},
			[]string{"read /w/a", "read /w/a"}},
		{"working directory follows chdir and children",
			[]string{
				`10 chdir("d") = 0`,
				`10 vfork( <unfinished ...>`,
				`11 access("x", F_OK) = 0`,
				`10 <... vfork resumed>) = 11`,
				`11 chdir("/tmp") = 0`,
				`10 access("y", F_OK) = 0`,
			},
			[]string{"stat /w/d", "stat /w/d/x", "stat /tmp", "stat /w/d/y"}},
		{"threads share the working directory",
			[]string{
				`10 clone3({flags=CLONE_VM|CLONE_FS|CLONE_THREAD, ...}, 88) = 11`,
				`11 chdir("d") = 0`,
				`10 access("y", F_OK) = 0`,
			},
			[]string{"stat /w/d", "stat /w/d/y"}},
		{"sockets",
			[]string{
				`10 bind(19<socket:[8454]>, {sa_family=AF_INET, sin_port=htons(0), sin_addr=inet_addr("127.0.0.1")}, 16) = 0`,
				`10 getsockname(19<socket:[8454]>, {sa_family=AF_INET, sin_port=htons(46829), sin_addr=inet_addr("127.0.0.1")}, [128 => 16]) = 0`,
				`10 connect(20<socket:[8455]>, {sa_family=AF_INET, sin_port=htons(46829), sin_addr=inet_addr("127.0.0.1")}, 16) = -1 EINPROGRESS (Operation now in progress)`,
				`10 connect(3<socket:[1]>, {sa_family=AF_INET6, sin6_port=htons(443), sin6_flowinfo=htonl(0), inet_pton(AF_INET6, "2606:2800::1", &sin6_addr), sin6_scope_id=0}, 28) = -1 ENETUNREACH (Network is unreachable)`,
				`10 connect(3<socket:[2]>, {sa_family=AF_UNIX, sun_path="/var/run/docker.sock"}, 23) = 0`,
				`10 connect(3<socket:[3]>, {sa_family=AF_UNIX, sun_path=@"x"}, 5) = 0`,
				`10 sendto(4<socket:[4]>, ""..., 29, MSG_NOSIGNAL, {sa_family=AF_INET, sin_port=htons(53), sin_addr=inet_addr("8.8.8.8")}, 16) = 29`,
				`10 sendto(4<socket:[4]>, ""..., 29, 0, NULL, 0) = 29`,
				`10 connect(3<socket:[5]>, {sa_family=AF_UNSPEC, sa_data=""}, 16) = 0`,
				`10 getsockname(0<socket:[7]>, {sa_family=AF_UNIX}, [128 => 2]) = 0`,
			},
			[]string{
				"bind 127.0.0.1:0 8454", "sockname 127.0.0.1:46829 8454", "connect 127.0.0.1:46829 8455 ok",
				"connect [2606:2800::1]:443 1", "connect unix:/var/run/docker.sock 2 ok", "connect unix:@x 3 ok",
				"connect 8.8.8.8:53 4 ok",
			}},
		{"kernel interfaces that hide reads",
			[]string{
				`10 io_uring_setup(256, {flags=0}) = -1 ENOSYS (Function not implemented) (INJECTED)`,
				`10 io_uring_setup(256, {flags=0}) = 4<anon_inode:[io_uring]>`,
				`10 ptrace(PTRACE_TRACEME) = -1 EPERM (Operation not permitted)`,
				`10 open_by_handle_at(3</w>, {handle_bytes=8}, O_RDONLY) = 4</w/a>`,
				`10 chroot("/x") = 0`,
			},
			[]string{"issue io-uring", "issue ptrace", "issue file-handle", "issue unhandled-syscall"}},
		{"noise is ignored",
			[]string{
				`10 --- SIGCHLD {si_signo=SIGCHLD, si_code=CLD_EXITED} ---`,
				`10 wait4(-1,  <unfinished ...>`,
				`10 <... wait4 resumed>[{WIFEXITED(s)}], 0, NULL) = 11`,
				`10 exit_group(0) = ?`,
			}, nil},
		{"signals name no file",
			[]string{
				`10 tgkill(10, 11, SIGURG)           = 0`,
				`10 kill(11, SIGTERM) = 0`,
				`10 pidfd_send_signal(3<anon_inode:[pidfd]>, 0, NULL, 0) = 0`,
				`10 tgkill(10, 12, SIGURG <unfinished ...>`,
			}, nil},
		{"a thread that died entering a call consumed nothing",
			[]string{`11 ???( <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"a relative socket name belongs to the process's directory",
			[]string{`10 connect(3<socket:[7]>, {sa_family=AF_UNIX, sun_path="s.sock"}, 110) = 0`},
			[]string{"connect unix:/w/s.sock 7 ok"}},
		{"a dying thread may show a number instead of ???",
			[]string{`11 syscall_0x4968( <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"a dying thread may leave before its path is read",
			[]string{`11 openat(AT_FDCWD</w>, 0x3e9938e7fbf0, O_RDONLY|O_CLOEXEC <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"an unreturned open with no path creates nothing to rely on",
			[]string{`11 openat(AT_FDCWD</w>, 0x3e99, O_WRONLY|O_CREAT|O_TRUNC, 0666 <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"an unreturned lookup with no path tells the program nothing",
			[]string{`11 newfstatat(AT_FDCWD</w>, 0xcc16963f306,  <unfinished ...>`, `12 chdir(0x94dd9e44240 <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"a thread may die before it execs anything",
			[]string{`11 execve(0x310a52db8c00, 0x310a52a900c0, 0x310a52e8e008 <unfinished ...>`, `11 +++ exited with 0 +++`}, nil},
		{"an unreturned removal stays flagged",
			[]string{`11 unlinkat(AT_FDCWD</w>, 0x3e99, 0 <unfinished ...>`, `11 +++ exited with 0 +++`}, []string{"issue incomplete-trace"}},
		{"an unreturned read of a known path still counts as read",
			[]string{`10 openat(AT_FDCWD</w>, "a.go", O_RDONLY|O_CLOEXEC <unfinished ...>`, `10 +++ exited with 0 +++`},
			[]string{"read /w/a.go"}},
		{"an unreturned lookup of a known path still counts",
			[]string{`10 newfstatat(AT_FDCWD</w>, "go.mod", <unfinished ...>`, `11 stat("/w/x",  <unfinished ...>`, `11 +++ exited with 0 +++`, `10 +++ exited with 0 +++`},
			[]string{"stat /w/go.mod", "stat /w/x"}},
		{"an unreturned change of timestamps is no input",
			[]string{`10 utimensat(AT_FDCWD</w>, "cache/x", [{tv_sec=1}, {tv_sec=1}], 0 <unfinished ...>`, `10 +++ exited with 0 +++`}, nil},
		{"the statx availability probe names no file",
			[]string{`10 statx(0</dev/null>, NULL, AT_STATX_SYNC_AS_STAT, STATX_ALL, NULL) = -1 EFAULT (Bad address)`}, nil},
		{"a path strace could not read stays flagged",
			[]string{`10 statx(AT_FDCWD</w>, 0x1234, AT_STATX_SYNC_AS_STAT, STATX_ALL, 0x2) = -1 EFAULT (Bad address)`},
			[]string{"issue unparsed-trace"}},
		{"garbage fails closed", []string{`10 what is this`}, []string{"issue unparsed-trace"}},
		{"relative path from an unknown process", []string{`10 access("/z", F_OK) = 0`, `99 access("a", F_OK) = 0`}, []string{"stat /z", "issue unparsed-trace"}},
		{"file call that never returned", []string{`10 openat(AT_FDCWD</w>, "a", O_WRONLY|O_CREAT <unfinished ...>`}, []string{"issue incomplete-trace"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, e := range parse(t, tc.lines...) {
				got = append(got, show(e))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestParseTruncatedTrace(t *testing.T) {
	for name, trace := range map[string]string{"empty": "", "no root exit": "10 access(\"/a\", F_OK) = 0\n"} {
		events, err := Parse(strings.NewReader(trace), "/w")
		if err != nil {
			t.Fatal(err)
		}
		if len(events) == 0 || events[len(events)-1].Issue.Code != core.IssueIncomplete {
			t.Errorf("%s: missing incomplete-trace issue: %v", name, events)
		}
	}
}
