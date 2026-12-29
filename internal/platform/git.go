package platform

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// Root returns the top directory of the current work tree.
func (System) Root(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse: %w", err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// Tree lists the tracked entries of a revision of the repository in dir.
func (System) Tree(ctx context.Context, dir, revision string) (core.Tree, error) {
	//nolint:gosec // Arguments are passed as a list and the revision cannot be an option.
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-tree", "-r", "-l", "-z", "--full-tree", "--end-of-options", revision).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %q: %w", revision, err)
	}
	tree := core.Tree{}
	for record := range strings.SplitSeq(string(out), "\x00") {
		if record == "" {
			continue
		}
		meta, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 {
			return nil, fmt.Errorf("git ls-tree: unexpected record %q", record)
		}
		tree[name] = core.Entry{Mode: fields[0], Hash: fields[2], Size: fields[3]}
	}
	return tree, nil
}
