package platform

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aam9063/skipproof/internal/core"
)

// Root returns the top directory of the current work tree.
func (System) Root(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", gitError("rev-parse", err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// Tree lists the tracked entries of a revision of the repository in dir.
func (System) Tree(ctx context.Context, dir, revision string) (core.Tree, error) {
	//nolint:gosec // Arguments are passed as a list and the revision cannot be an option.
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "ls-tree", "-r", "-l", "-z", "--full-tree", "--end-of-options", revision).Output()
	if err != nil {
		return nil, gitError("ls-tree "+revision, err)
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

// Resolve returns the commit hash of a revision.
func (System) Resolve(ctx context.Context, revision string) (string, error) {
	//nolint:gosec // Arguments are passed as a list and the revision cannot be an option.
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--end-of-options", revision+"^{commit}").Output()
	if err != nil {
		return "", gitError("rev-parse "+revision, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Blob returns the content of a blob of the repository in dir.
func (System) Blob(ctx context.Context, dir, hash string) ([]byte, error) {
	//nolint:gosec // Arguments are passed as a list and the hash comes from git.
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "cat-file", "blob", hash).Output()
	if err != nil {
		return nil, gitError("cat-file "+hash, err)
	}
	return out, nil
}

// Modified lists the tracked files of the repository in dir that differ from
// HEAD in the index or the work tree.
func (System) Modified(ctx context.Context, dir string) ([]string, error) {
	//nolint:gosec // Arguments are passed as a list.
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--name-only", "--no-renames", "-z", "HEAD").Output()
	if err != nil {
		return nil, gitError("diff", err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

// gitError keeps what git said, which is the only explanation of its status.
func gitError(what string, err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Errorf("git %s: %w: %s", what, err, strings.TrimSpace(string(exit.Stderr)))
	}
	return fmt.Errorf("git %s: %w", what, err)
}
