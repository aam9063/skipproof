// Package strace runs commands under strace and parses what it wrote.
package strace

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// workingDir is shared between processes created with CLONE_FS.
type workingDir struct{ path string }

type line struct {
	pid  int
	text string
}

type call struct {
	name       string
	args       []string
	ret        string // "-1", "0", "3", "?"
	annotation string // path or object behind a returned descriptor
	errno      string
}

func (c call) failed() bool { return c.ret == "-1" }

func (c call) arg(i int) string {
	if i < len(c.args) {
		return c.args[i]
	}
	return ""
}

// Parse reads the output of `strace -f -y -q -o`, for a command started in cwd.
// Anything it cannot interpret becomes an issue event.
func Parse(r io.Reader, cwd string) ([]core.Event, error) {
	lines, err := readLines(r)
	if err != nil {
		return nil, err
	}
	p := &parser{procs: map[int]*workingDir{}, pending: map[int]string{}}
	if len(lines) == 0 {
		p.issue(core.IssueIncomplete, "empty trace")
		return p.events, nil
	}
	root := lines[0].pid
	p.procs[root] = &workingDir{path: cwd}
	children := findChildren(lines)
	rootExited := false
	for i, l := range lines {
		for _, child := range children[i] {
			p.inherit(child)
		}
		if l.pid == root && (strings.HasPrefix(l.text, "+++ exited") || strings.HasPrefix(l.text, "+++ killed")) {
			rootExited = true
		}
		p.line(l)
	}
	for _, pid := range slices.Sorted(maps.Keys(p.pending)) {
		p.abandoned(pid, p.pending[pid])
	}
	if !rootExited {
		p.issue(core.IssueIncomplete, "no exit status for the command")
	}
	return p.events, nil
}

// abandoned handles a call that never returned.
func (p *parser) abandoned(pid int, text string) {
	name, _, _ := strings.Cut(text, "(")
	switch {
	// Timestamps are not an input, whether or not they changed.
	case processOnly[name] || unreadable(name) || unnamedRead(text) || name == "utimensat":
	case namedRead.MatchString(text):
		// The path is known, so counting the lookup is the safe side.
		if c, ok := parseCall(text + ") = 0"); ok {
			p.call(pid, c)
			return
		}
		fallthrough
	default:
		p.issue(core.IssueIncomplete, name+" did not return")
	}
}

func readLines(r io.Reader) ([]line, error) {
	var lines []line
	reader := bufio.NewReader(r)
	for {
		raw, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("read trace: %w", err)
		}
		if text := strings.TrimRight(raw, "\n"); text != "" {
			pid, rest, _ := strings.Cut(text, " ")
			n, convErr := strconv.Atoi(pid)
			if convErr != nil {
				n, rest = -1, text
			}
			lines = append(lines, line{pid: n, text: strings.TrimLeft(rest, " ")})
		}
		if err != nil {
			return lines, nil
		}
	}
}

type child struct {
	parent, pid int
	sharesDir   bool
}

// findChildren indexes each new process by the line where its creation started,
// because a child can appear before the call that created it returns.
func findChildren(lines []line) map[int][]child {
	children := map[int][]child{}
	type start struct {
		index int
		text  string
	}
	pending := map[int]start{}
	for i, l := range lines {
		s := start{index: i, text: l.text}
		if head, ok := strings.CutSuffix(l.text, " <unfinished ...>"); ok {
			pending[l.pid] = start{index: i, text: head}
			continue
		}
		if rest, ok := resumed(l.text); ok {
			s = start{index: pending[l.pid].index, text: pending[l.pid].text + rest}
		}
		c, ok := parseCall(s.text)
		if !ok {
			continue
		}
		switch c.name {
		case "clone", "clone3", "fork", "vfork":
			if pid, err := strconv.Atoi(c.ret); err == nil && pid > 0 {
				shares := strings.Contains(strings.Join(c.args, ","), "CLONE_FS")
				children[s.index] = append(children[s.index], child{parent: l.pid, pid: pid, sharesDir: shares})
			}
		}
	}
	return children
}

func resumed(text string) (string, bool) {
	if !strings.HasPrefix(text, "<... ") {
		return "", false
	}
	_, rest, ok := strings.Cut(text, " resumed>")
	return rest, ok
}

type parser struct {
	procs   map[int]*workingDir
	pending map[int]string
	events  []core.Event
}

func (p *parser) inherit(c child) {
	parent := p.procs[c.parent]
	switch {
	case parent == nil:
		delete(p.procs, c.pid)
	case c.sharesDir:
		p.procs[c.pid] = parent
	default:
		p.procs[c.pid] = &workingDir{path: parent.path}
	}
}

func (p *parser) issue(code, detail string) {
	p.events = append(p.events, core.Event{Op: core.OpIssue, Issue: core.Issue{Code: code, Detail: detail}})
}

func (p *parser) line(l line) {
	switch {
	case strings.HasPrefix(l.text, "--- "):
		return
	case strings.HasPrefix(l.text, "+++ superseded by execve in pid "):
		// The calling thread takes over the process id of the leader.
		fields := strings.Fields(l.text)
		if thread, err := strconv.Atoi(fields[len(fields)-2]); err == nil {
			p.pending[l.pid] = p.pending[thread]
			delete(p.pending, thread)
		}
		return
	case strings.HasPrefix(l.text, "+++ "):
		return
	}
	if head, ok := strings.CutSuffix(l.text, " <unfinished ...>"); ok {
		p.pending[l.pid] = head
		return
	}
	text := l.text
	if rest, ok := resumed(text); ok {
		text = p.pending[l.pid] + rest
		delete(p.pending, l.pid)
	}
	c, ok := parseCall(text)
	if !ok {
		p.issue(core.IssueUnparsed, l.text)
		return
	}
	p.call(l.pid, c)
}

// parseCall splits `name(args) = result`.
func parseCall(text string) (call, bool) {
	name, rest, ok := strings.Cut(text, "(")
	if !ok || name == "" || strings.ContainsAny(name, " <") {
		return call{}, false
	}
	args, tail, ok := splitArgs(rest)
	if !ok {
		return call{}, false
	}
	tail, ok = strings.CutPrefix(strings.TrimLeft(tail, " "), "=")
	if !ok {
		return call{}, false
	}
	tail = strings.TrimLeft(tail, " ")
	end := strings.IndexAny(tail, " <")
	if end < 0 {
		return call{name: name, args: args, ret: tail}, true
	}
	c := call{name: name, args: args, ret: tail[:end]}
	if tail[end] == '<' {
		c.annotation = annotation(tail[end:])
	} else if c.failed() {
		c.errno, _, _ = strings.Cut(tail[end+1:], " ")
	}
	return c, true
}

// splitArgs splits at top-level commas up to the closing parenthesis, skipping
// quoted strings and descriptor annotations.
func splitArgs(s string) (args []string, tail string, ok bool) {
	depth, angle, start := 0, 0, 0
	quoted := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted:
			switch c {
			case '\\':
				i++
			case '"':
				quoted = false
			}
		case angle > 0:
			switch c {
			case '<':
				angle++
			case '>':
				angle--
			}
		case c == '"':
			quoted = true
		case c == '<' && i > 0 && isWord(s[i-1]):
			angle++
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ']' || c == '}' || (c == ')' && depth > 0):
			depth--
		case c == ')':
			if last := strings.TrimSpace(s[start:i]); last != "" {
				args = append(args, last)
			}
			return args, s[i+1:], true
		case c == ',' && depth == 0:
			args = append(args, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return nil, "", false
}

func isWord(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// annotation returns the decoded text of a leading <...>.
func annotation(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			depth++
		case '>':
			if depth--; depth == 0 {
				return unescape(s[1:i])
			}
		}
	}
	return ""
}

// unquote decodes a quoted argument. It rejects truncated strings.
func unquote(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	return unescape(s[1 : len(s)-1]), true
}

// unescape decodes the C escapes strace uses.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			out = append(out, s[i])
			continue
		}
		i++
		switch c := s[i]; c {
		case 'n':
			out = append(out, '\n')
		case 't':
			out = append(out, '\t')
		case 'r':
			out = append(out, '\r')
		case 'v':
			out = append(out, '\v')
		case 'f':
			out = append(out, '\f')
		case 'x':
			if i+2 < len(s) {
				if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
					out = append(out, byte(n))
					i += 2
					continue
				}
			}
			out = append(out, c)
		case '0', '1', '2', '3', '4', '5', '6', '7':
			n := 0
			for j := 0; j < 3 && i < len(s) && s[i] >= '0' && s[i] <= '7'; j++ {
				n = n*8 + int(s[i]-'0')
				i++
			}
			i--
			out = append(out, byte(n&0xff))
		default:
			out = append(out, c)
		}
	}
	return string(out)
}
