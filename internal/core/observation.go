package core

// Kind is what a traced command learned about a path.
type Kind string

// Observation kinds.
const (
	KindContent Kind = "content"
	// KindExists is what a stat shows: presence, type, mode and size.
	KindExists  Kind = "exists"
	KindListing Kind = "listing"
	KindAbsent  Kind = "absent"
)

// Observation is one input of a job, as a path relative to the work tree.
type Observation struct {
	Path string `json:"path"`
	Kind Kind   `json:"kind"`
}

// Issue is a reason that makes a job non-reusable.
type Issue struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Issue codes. They are stable.
const (
	IssueExternalNetwork = "network-external"
	IssueLocalService    = "network-local-service"
	IssueUnixSocket      = "unix-socket"
	IssueIOUring         = "io-uring"
	IssuePtrace          = "ptrace"
	IssueRenamedDir      = "renamed-directory"
	IssueFileHandle      = "file-handle"
	IssueSymlinkLoop     = "symlink-loop"
	IssueUnhandled       = "unhandled-syscall"
	IssueUnparsed        = "unparsed-trace"
	IssueNoContext       = "no-commit-or-configuration"
	IssueIncomplete      = "incomplete-trace"
)

// Op is a file or network operation performed by a traced process.
type Op int

// Operations. Paths in events are absolute and not yet cleaned.
const (
	OpRead Op = iota + 1
	OpStat
	OpList
	OpMissing
	OpReadLink
	OpCreate // the previous content is discarded or there was none
	OpModify // written while keeping the previous content
	OpRemove
	OpRename
	OpConnect
	OpBind
	OpSockName
	OpIssue
)

// Event is one operation from a trace, in trace order.
type Event struct {
	Op   Op
	Path string
	To   string // destination of OpRename

	NoFollow  bool // the final path component is not followed
	Exclusive bool // OpCreate succeeded only because the path did not exist

	Address   string // "ip:port", "[ip]:port" or "unix:path"
	Socket    string // identifies a socket across OpBind and OpSockName
	Succeeded bool   // the OpConnect reached something

	Issue Issue
}
