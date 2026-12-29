package backtest

import (
	"context"
	"errors"
	"time"

	"github.com/aam9063/skipproof/internal/core"
)

// Pull is a merged pull request.
type Pull struct {
	Number     int
	Base, Head string // commit hashes
}

// CIRun is a workflow run of one commit.
type CIRun struct {
	ID       int64
	Workflow string // path of the workflow file
	Event    string
	Start    time.Time
	Attempt  int
	Done     bool // every job of this attempt has finished
}

// ErrUnavailable marks what one pull request lacks, such as a commit that is
// gone. Any other error of a Source ends the backtest.
var ErrUnavailable = errors.New("unavailable")

// Job is one attempt of a job of a run.
type Job struct {
	Name       string
	Conclusion string
	Attempt    int
	Start, End time.Time
}

// Source reads the history of a repository. Implementations cache what cannot
// change, so that an interrupted backtest resumes.
type Source interface {
	MergedPulls(ctx context.Context, limit int) ([]Pull, error)
	MergeBase(ctx context.Context, base, head string) (string, error)
	Tree(ctx context.Context, commit string) (core.Tree, error)
	Runs(ctx context.Context, commit string) ([]CIRun, error)
	Jobs(ctx context.Context, run CIRun) ([]Job, error)
	Blob(ctx context.Context, hash string) ([]byte, error)
}
