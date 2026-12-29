// Package github reads a repository's history from the GitHub REST API.
package github

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/aam9063/skipproof/internal/core"
	"github.com/aam9063/skipproof/internal/features/backtest"
)

const pageSize = 100

// Client reads one repository. Responses that cannot change are cached on disk.
type Client struct {
	API        string // base URL, such as https://api.github.com
	Repository string // owner/name
	Token      string // sent only to API
	CacheDir   string // empty disables the cache
	Refresh    bool   // ignore what is cached
	HTTP       *http.Client
	Log        io.Writer
	Sleep      func(context.Context, time.Duration) error
}

var _ backtest.Source = (*Client)(nil)

// New returns a client for repository. API defaults to github.com, and the
// cache to a directory of the user.
func New(api, repository, token, cacheDir string, refresh bool, log io.Writer) (*Client, error) {
	if api == "" {
		api = "https://api.github.com"
	}
	if err := secure(api); err != nil {
		return nil, err
	}
	if cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("find a cache directory, or pass --cache: %w", err)
		}
		cacheDir = filepath.Join(base, "skipproof")
	}
	return &Client{
		API: api, Repository: repository, Token: token, CacheDir: cacheDir, Refresh: refresh,
		HTTP: &http.Client{Timeout: time.Minute}, Log: log, Sleep: Sleep,
	}, nil
}

// secure rejects an API that would receive the token in clear text.
func secure(api string) error {
	u, err := url.Parse(api)
	if err != nil {
		return fmt.Errorf("API address: %w", err)
	}
	if u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback() {
		return nil
	}
	return fmt.Errorf("API address %s: only https may receive a token", u.Redacted())
}

// Sleep waits for d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *Client) cachePath(endpoint, accept string) string {
	sum := sha256.Sum256([]byte(c.API + "\x00" + c.Repository + "\x00" + endpoint + "\x00" + accept))
	return filepath.Join(c.CacheDir, hex.EncodeToString(sum[:]))
}

// get fetches repos/{repository}/{endpoint}. cache says the answer is final.
func (c *Client) get(ctx context.Context, endpoint, accept string, cache bool) ([]byte, error) {
	cache = cache && c.CacheDir != ""
	if cache && !c.Refresh {
		data, err := os.ReadFile(c.cachePath(endpoint, accept))
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read cache: %w", err)
		}
	}
	data, err := c.fetch(ctx, endpoint, accept)
	if err != nil {
		return nil, err
	}
	// A proxy's error page must not become the answer of every later run.
	if accept == jsonType && !json.Valid(data) {
		return nil, fmt.Errorf("GET %s: the answer is not JSON", endpoint)
	}
	if !cache {
		return data, nil
	}
	// The answer is good even if it cannot be kept.
	if err := keep(c.cachePath(endpoint, accept), data); err != nil {
		_, _ = fmt.Fprintf(c.Log, "skipproof: not cached: %v\n", err) // only a notice
	}
	return data, nil
}

// keep writes a cache entry. Renaming keeps an interrupted write from looking
// like an answer, and the unique name lets two runs share a cache.
func keep(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "*.tmp")
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return os.Rename(file.Name(), path)
}

// maxAttempts bounds retries after rate limits, server and network errors.
const maxAttempts = 6

func (c *Client) fetch(ctx context.Context, endpoint, accept string) ([]byte, error) {
	target := strings.TrimSuffix(c.API, "/") + "/repos/" + c.Repository + "/" + endpoint
	for attempt := 1; ; attempt++ {
		status, header, body, err := c.do(ctx, target, accept)
		var wait time.Duration
		retry := false
		switch {
		case err != nil:
			wait, retry = time.Duration(attempt)*2*time.Second, ctx.Err() == nil
		case status == http.StatusOK:
			return body, nil
		default:
			wait, retry = retryAfter(status, header, message(body), attempt, time.Now())
		}
		if !retry || attempt == maxAttempts {
			return nil, failure(endpoint, status, body, err)
		}
		// Waiting is only worth reporting; a failed write changes nothing.
		_, _ = fmt.Fprintf(c.Log, "skipproof: %v; trying again in %s\n", failure(endpoint, status, body, err), wait.Round(time.Second))
		if err := c.Sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

func failure(endpoint string, status int, body []byte, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("GET %s: %w", endpoint, err)
	case status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: GET %s: %s", backtest.ErrUnavailable, endpoint, message(body))
	}
	return fmt.Errorf("GET %s: %s: %s", endpoint, http.StatusText(status), message(body))
}

func (c *Client) do(ctx context.Context, target, accept string) (status int, header http.Header, body []byte, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	request.Header.Set("Accept", accept)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "skipproof")
	if c.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.Token)
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	body, err = io.ReadAll(response.Body)
	return response.StatusCode, response.Header, body, err
}

// retryAfter follows the documented rate limit headers:
// https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api
func retryAfter(status int, h http.Header, detail string, attempt int, now time.Time) (time.Duration, bool) {
	limited := status == http.StatusForbidden || status == http.StatusTooManyRequests
	if seconds, err := strconv.Atoi(h.Get("Retry-After")); limited && err == nil {
		return time.Duration(seconds) * time.Second, true
	}
	if limited && h.Get("X-Ratelimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(h.Get("X-Ratelimit-Reset"), 10, 64); err == nil {
			return max(time.Unix(reset, 0).Sub(now), 0) + time.Second, true
		}
	}
	// A secondary limit may come with neither header.
	if status == http.StatusTooManyRequests || limited && strings.Contains(detail, "rate limit") {
		return time.Minute, true
	}
	if status >= http.StatusInternalServerError {
		return time.Duration(attempt) * 2 * time.Second, true
	}
	return 0, false
}

func message(body []byte) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &e) != nil || e.Message == "" {
		return "no detail"
	}
	return e.Message
}

const jsonType = "application/vnd.github+json"

func (c *Client) decode(ctx context.Context, endpoint string, cache bool, out any) error {
	data, err := c.get(ctx, endpoint, jsonType, cache)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s: %w", endpoint, err)
	}
	return nil
}

// MergedPulls lists the most recently updated merged pull requests. The list
// changes, so it is never cached.
func (c *Client) MergedPulls(ctx context.Context, limit int) ([]backtest.Pull, error) {
	var pulls []backtest.Pull
	for page := 1; len(pulls) < limit; page++ {
		var batch []struct {
			Number   int        `json:"number"`
			MergedAt *time.Time `json:"merged_at"`
			Base     struct {
				SHA string `json:"sha"`
			} `json:"base"`
			Head struct {
				SHA string `json:"sha"`
			} `json:"head"`
		}
		endpoint := fmt.Sprintf("pulls?state=closed&sort=updated&direction=desc&per_page=%d&page=%d", pageSize, page)
		if err := c.decode(ctx, endpoint, false, &batch); err != nil {
			return nil, err
		}
		for _, p := range batch {
			if p.MergedAt != nil && len(pulls) < limit {
				pulls = append(pulls, backtest.Pull{Number: p.Number, Base: p.Base.SHA, Head: p.Head.SHA})
			}
		}
		if len(batch) < pageSize {
			break
		}
	}
	return pulls, nil
}

// MergeBase returns the common ancestor of two commits.
func (c *Client) MergeBase(ctx context.Context, base, head string) (string, error) {
	var comparison struct {
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	endpoint := "compare/" + url.PathEscape(base) + "..." + url.PathEscape(head) + "?per_page=1"
	if err := c.decode(ctx, endpoint, true, &comparison); err != nil {
		return "", err
	}
	if comparison.MergeBase.SHA == "" {
		return "", fmt.Errorf("%w: no merge base", backtest.ErrUnavailable)
	}
	return comparison.MergeBase.SHA, nil
}

// Tree lists the files of a commit.
func (c *Client) Tree(ctx context.Context, commit string) (core.Tree, error) {
	var listing struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path, Mode, Type, SHA string
			Size                  *int64
		} `json:"tree"`
	}
	if err := c.decode(ctx, "git/trees/"+url.PathEscape(commit)+"?recursive=1", true, &listing); err != nil {
		return nil, err
	}
	if listing.Truncated {
		return nil, fmt.Errorf("%w: the tree is too large for the API to list", backtest.ErrUnavailable)
	}
	tree := core.Tree{}
	for _, e := range listing.Tree {
		if e.Type == "tree" {
			continue
		}
		size := "-"
		if e.Size != nil {
			size = strconv.FormatInt(*e.Size, 10)
		}
		tree[e.Path] = core.Entry{Mode: e.Mode, Hash: e.SHA, Size: size}
	}
	return tree, nil
}

// Runs lists the workflow runs of a commit. A re-run changes the answer, so it
// is never cached.
func (c *Client) Runs(ctx context.Context, commit string) ([]backtest.CIRun, error) {
	var runs []backtest.CIRun
	for page := 1; ; page++ {
		var batch struct {
			Runs []struct {
				ID      int64     `json:"id"`
				Path    string    `json:"path"`
				Event   string    `json:"event"`
				Created time.Time `json:"created_at"`
				Status  string    `json:"status"`
				Attempt int       `json:"run_attempt"`
			} `json:"workflow_runs"`
		}
		endpoint := fmt.Sprintf("actions/runs?head_sha=%s&per_page=%d&page=%d", url.QueryEscape(commit), pageSize, page)
		if err := c.decode(ctx, endpoint, false, &batch); err != nil {
			return nil, err
		}
		for _, r := range batch.Runs {
			path, _, _ := strings.Cut(r.Path, "@")
			runs = append(runs, backtest.CIRun{ID: r.ID, Workflow: path, Event: r.Event, Start: r.Created, Attempt: r.Attempt, Done: r.Status == "completed"})
		}
		if len(batch.Runs) < pageSize {
			return runs, nil
		}
	}
}

// Jobs lists every attempt of the jobs of a run. The answer is final once the
// run is, and a re-run asks under a new attempt number.
func (c *Client) Jobs(ctx context.Context, run backtest.CIRun) ([]backtest.Job, error) {
	var jobs []backtest.Job
	for page := 1; ; page++ {
		var batch struct {
			Jobs []struct {
				Name       string    `json:"name"`
				Conclusion string    `json:"conclusion"`
				Attempt    int       `json:"run_attempt"`
				Started    time.Time `json:"started_at"`
				Completed  time.Time `json:"completed_at"`
			} `json:"jobs"`
		}
		// The attempt is only there to key the cache; the API ignores it.
		endpoint := fmt.Sprintf("actions/runs/%d/jobs?filter=all&per_page=%d&page=%d&attempt=%d", run.ID, pageSize, page, run.Attempt)
		if err := c.decode(ctx, endpoint, run.Done, &batch); err != nil {
			return nil, err
		}
		for _, j := range batch.Jobs {
			jobs = append(jobs, backtest.Job{Name: j.Name, Conclusion: j.Conclusion, Attempt: j.Attempt, Start: j.Started, End: j.Completed})
		}
		if len(batch.Jobs) < pageSize {
			return jobs, nil
		}
	}
}

// Blob returns the content of a file by its hash.
func (c *Client) Blob(ctx context.Context, hash string) ([]byte, error) {
	return c.get(ctx, "git/blobs/"+url.PathEscape(hash), "application/vnd.github.raw+json", true)
}
