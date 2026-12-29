package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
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
		default:
			reply(t, w, `{"merge_base_commit":{"sha":"base"}}`)
		}
	})
	got, err := c.MergeBase(context.Background(), "a", "b")
	if err != nil || got != "base" || len(*waits) != 3 || (*waits)[0] != 7*time.Second || (*waits)[1] < 50*time.Second {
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
