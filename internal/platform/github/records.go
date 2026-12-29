package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/aam9063/skipproof/internal/features/fetch"
)

// Published reads what the runs of a repository published. Nothing is cached:
// the newest run is what matters.
type Published struct{ *Client }

var _ fetch.Source = Published{}

// Runs lists the latest finished runs of a workflow file on a branch.
func (p Published) Runs(ctx context.Context, workflow, branch string) ([]fetch.Run, error) {
	var page struct {
		Runs []struct {
			ID         int64  `json:"id"`
			Event      string `json:"event"`
			Branch     string `json:"head_branch"`
			Repository struct {
				Name string `json:"full_name"`
			} `json:"head_repository"`
		} `json:"workflow_runs"`
	}
	// exclude_pull_requests only trims the response. Which runs to trust is
	// decided by the caller.
	endpoint := fmt.Sprintf("actions/workflows/%s/runs?branch=%s&status=completed&exclude_pull_requests=true&per_page=%d",
		url.PathEscape(workflow), url.QueryEscape(branch), pageSize)
	if err := p.decode(ctx, endpoint, false, &page); err != nil {
		return nil, err
	}
	runs := make([]fetch.Run, 0, len(page.Runs))
	for _, r := range page.Runs {
		runs = append(runs, fetch.Run{ID: r.ID, Event: r.Event, Branch: r.Branch, Repository: r.Repository.Name})
	}
	return runs, nil
}

// Archive downloads the named artifact of a run, or nothing if it has none.
func (p Published) Archive(ctx context.Context, run int64, name string) ([]byte, error) {
	data, err := p.get(ctx, fmt.Sprintf("actions/runs/%d/artifacts?name=%s", run, url.QueryEscape(name)), jsonType, false)
	if err != nil {
		return nil, err
	}
	var list struct {
		Artifacts []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Expired bool   `json:"expired"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode the artifacts of run %d: %w", run, err)
	}
	for _, a := range list.Artifacts {
		if strings.EqualFold(a.Name, name) && !a.Expired {
			return p.get(ctx, fmt.Sprintf("actions/artifacts/%d/zip", a.ID), "application/vnd.github+json, application/zip", false)
		}
	}
	return nil, nil
}
