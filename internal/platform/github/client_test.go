package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aam9063/skipproof/internal/features/backtest"
	"github.com/aam9063/skipproof/internal/features/fetch"
)

func client(t *testing.T, handler http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	var waits []time.Duration
	c, err := New(server.URL, "o/r", "tok", t.TempDir(), false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	c.Sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	return c, &waits
}

func reply(t *testing.T, w http.ResponseWriter, format string, args ...any) {
	t.Helper()
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		t.Error(err)
	}
}

func TestMergedPullsPaginatesAndKeepsOnlyMerged(t *testing.T) {
	c, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || !strings.HasPrefix(r.URL.Path, "/repos/o/r/pulls") {
			t.Errorf("request %s %q", r.URL, r.Header.Get("Authorization"))
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		items := make([]string, pageSize)
		for i := range items {
			merged := "null"
			if i%2 == 0 {
				merged = `"2026-01-01T00:00:00Z"`
			}
			items[i] = fmt.Sprintf(`{"number":%d,"merged_at":%s,"base":{"sha":"b"},"head":{"sha":"h"}}`, page*1000+i, merged)
		}
		reply(t, w, "[%s]", strings.Join(items, ","))
	})
	pulls, err := c.MergedPulls(context.Background(), 60)
	if err != nil || len(pulls) != 60 || pulls[0].Number != 1000 || pulls[50].Number != 2000 {
		t.Fatalf("%d pulls, %v", len(pulls), err)
	}
}

func TestCacheResumesWithoutAskingAgain(t *testing.T) {
	asked := 0
	c, _ := client(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		reply(t, w, `{"tree":[{"path":"a","mode":"100644","type":"blob","sha":"1","size":3},{"path":"d","mode":"040000","type":"tree","sha":"2"},{"path":"m","mode":"160000","type":"commit","sha":"3"}]}`)
	})
	for range 2 {
		tree, err := c.Tree(context.Background(), "abc")
		if err != nil || len(tree) != 2 || tree["a"].Size != "3" || tree["m"].Mode != "160000" {
			t.Fatalf("%v %v", tree, err)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	c.Refresh = true
	if _, err := c.Tree(context.Background(), "abc"); err != nil || asked != 2 {
		t.Errorf("refresh asked %d times, %v", asked, err)
	}
}

func TestRateLimitIsWaitedOut(t *testing.T) {
	asked := 0
	c, waits := client(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		switch asked {
		case 1:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusForbidden)
		case 2:
			w.Header().Set("X-Ratelimit-Remaining", "0")
			w.Header().Set("X-Ratelimit-Reset", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
		case 3:
			w.WriteHeader(http.StatusBadGateway)
		case 4:
			w.WriteHeader(http.StatusForbidden)
			reply(t, w, `{"message":"You have exceeded a secondary rate limit"}`)
		case 5:
			panic(http.ErrAbortHandler) // the connection drops
		default:
			reply(t, w, `{"merge_base_commit":{"sha":"base"}}`)
		}
	})
	// Without reuse, the client does not resend a dropped request on its own.
	c.HTTP = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	got, err := c.MergeBase(context.Background(), "a", "b")
	if err != nil || got != "base" || len(*waits) != 5 || (*waits)[3] != time.Minute || (*waits)[0] != 7*time.Second || (*waits)[1] < 50*time.Second {
		t.Fatalf("%q %v, waits %v", got, err, *waits)
	}
}

func TestErrorsAreNotCachedOrRetried(t *testing.T) {
	asked := 0
	c, waits := client(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(http.StatusForbidden)
		reply(t, w, `{"message":"no access"}`)
	})
	for range 2 {
		if _, err := c.Blob(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "no access") {
			t.Fatal(err)
		}
	}
	if asked != 2 || len(*waits) != 0 {
		t.Errorf("asked %d, waits %v", asked, *waits)
	}
}

func TestOnlyFinishedRunsAreCached(t *testing.T) {
	asked := map[string]int{}
	c, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		asked[r.URL.Path]++
		if strings.HasSuffix(r.URL.Path, "/jobs") {
			reply(t, w, `{"jobs":[{"name":"a"}]}`)
			return
		}
		reply(t, w, `{"workflow_runs":[{"id":1,"path":".github/workflows/ci.yml@main","status":"completed","run_attempt":1},{"id":2,"status":"in_progress"}]}`)
	})
	for range 2 {
		runs, err := c.Runs(context.Background(), "abc")
		if err != nil || len(runs) != 2 || !runs[0].Done || runs[1].Done || runs[0].Workflow != ".github/workflows/ci.yml" {
			t.Fatalf("%+v %v", runs, err)
		}
		for _, run := range runs {
			if _, err := c.Jobs(context.Background(), run); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := map[string]int{"/repos/o/r/actions/runs": 2, "/repos/o/r/actions/runs/1/jobs": 1, "/repos/o/r/actions/runs/2/jobs": 2}
	if !maps.Equal(asked, want) {
		t.Errorf("asked %v", asked)
	}
}

func TestMissingIsToldApartFromRefused(t *testing.T) {
	for status, missing := range map[int]bool{404: true, 422: true, 401: false, 403: false} {
		c, _ := client(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		_, err := c.Tree(context.Background(), "abc")
		if err == nil || errors.Is(err, backtest.ErrUnavailable) != missing {
			t.Errorf("%d: %v", status, err)
		}
	}
}

func TestAPageThatIsNotJSONIsNotCached(t *testing.T) {
	asked := 0
	c, _ := client(t, func(w http.ResponseWriter, _ *http.Request) {
		asked++
		reply(t, w, "<html>")
	})
	for range 2 {
		if _, err := c.Tree(context.Background(), "abc"); err == nil {
			t.Fatal("accepted")
		}
	}
	if asked != 2 {
		t.Errorf("asked %d", asked)
	}
}

func TestTheTokenNeedsAnEncryptedAPI(t *testing.T) {
	for api, ok := range map[string]bool{"https://ghe.example/api/v3": true, "http://127.0.0.1:1": true, "http://ghe.example": false, "ftp://x": false} {
		if _, err := New(api, "o/r", "tok", t.TempDir(), false, io.Discard); (err == nil) != ok {
			t.Errorf("%s: %v", api, err)
		}
	}
}

func TestPublishedRecords(t *testing.T) {
	c, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/actions/workflows/ci.yml/runs":
			if r.URL.Query().Get("branch") != "main" || r.URL.Query().Get("status") != "completed" {
				t.Errorf("query %s", r.URL.RawQuery)
			}
			reply(t, w, `{"workflow_runs":[{"id":4,"event":"push","head_branch":"main","head_repository":{"full_name":"o/r"}}]}`)
		case "/repos/o/r/actions/runs/4/artifacts":
			reply(t, w, `{"artifacts":[{"id":1,"name":"skipproof-records","expired":true},{"id":2,"name":"skipproof-records"}]}`)
		case "/repos/o/r/actions/runs/5/artifacts":
			reply(t, w, `{"artifacts":[]}`)
		case "/repos/o/r/actions/artifacts/2/zip":
			http.Redirect(w, r, "/blob", http.StatusFound)
		case "/blob":
			reply(t, w, "PK-bytes")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	p := Publisher{c}
	runs, err := p.Runs(context.Background(), "ci.yml", "main")
	if err != nil || len(runs) != 1 || runs[0] != (fetch.Run{ID: 4, Event: "push", Branch: "main", Repository: "o/r"}) {
		t.Fatalf("%v %v", runs, err)
	}
	if data, err := p.Archive(context.Background(), 4, "skipproof-records"); err != nil || string(data) != "PK-bytes" {
		t.Errorf("%q %v", data, err)
	}
	if data, err := p.Archive(context.Background(), 5, "skipproof-records"); err != nil || data != nil {
		t.Errorf("%q %v", data, err)
	}
}
