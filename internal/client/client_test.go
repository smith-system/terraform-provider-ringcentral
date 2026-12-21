package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fake struct {
	*httptest.Server
	tokens atomic.Int32
	slept  []time.Duration
}

func newFake(t *testing.T, api http.HandlerFunc) (*fake, *Client) {
	t.Helper()
	f := &fake{}
	mux := http.NewServeMux()
	mux.HandleFunc("/restapi/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ := r.BasicAuth()
		_ = r.ParseForm()
		if user != "id" || pass != "secret" || r.Form.Get("grant_type") != jwtGrant || r.Form.Get("assertion") != "jwt" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid JWT"}`))
			return
		}
		n := f.tokens.Add(1)
		_, _ = fmt.Fprintf(w, `{"access_token":"tok%d","expires_in":3600}`, n)
	})
	mux.HandleFunc("/", api)
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	c, err := New(Config{ServerURL: f.URL, ClientID: "id", ClientSecret: "secret", JWT: "jwt"})
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(_ context.Context, d time.Duration) error {
		f.slept = append(f.slept, d)
		c.now = func() time.Time { return time.Now().Add(sum(f.slept)) }
		return nil
	}
	return f, c
}

func sum(ds []time.Duration) time.Duration {
	var total time.Duration
	for _, d := range ds {
		total += d
	}
	return total
}

func TestNewValidatesConfig(t *testing.T) {
	if _, err := New(Config{ClientID: "id", ClientSecret: "secret"}); err == nil {
		t.Fatal("expected an error without a JWT")
	}
	if _, err := New(Config{ClientID: "id", ClientSecret: "secret", JWT: "jwt", ServerURL: "not a url"}); err == nil {
		t.Fatal("expected an error for a bad server URL")
	}
}

func TestTokenIsFetchedOnceAndSent(t *testing.T) {
	var seen []string
	f, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"id":"1"}`))
	})
	for range 3 {
		var out struct{ ID ID }
		if err := c.Get(context.Background(), Account, GroupLight, &out); err != nil {
			t.Fatal(err)
		}
		if out.ID != "1" {
			t.Fatalf("id = %q", out.ID)
		}
	}
	if f.tokens.Load() != 1 {
		t.Fatalf("token requests = %d, want 1", f.tokens.Load())
	}
	if seen[0] != "Bearer tok1" {
		t.Fatalf("authorization = %q", seen[0])
	}
}

func TestBadCredentialsReportTheOAuthError(t *testing.T) {
	_, c := newFake(t, func(http.ResponseWriter, *http.Request) {})
	c.cfg.JWT = "wrong"
	err := c.Get(context.Background(), Account, GroupLight, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid_grant Invalid JWT") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnauthorizedRefreshesTheTokenOnce(t *testing.T) {
	calls := 0
	f, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") == "Bearer tok1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if err := c.Get(context.Background(), Account, GroupLight, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || f.tokens.Load() != 2 {
		t.Fatalf("calls = %d, tokens = %d", calls, f.tokens.Load())
	}
}

func TestRateLimitWaitsForRetryAfter(t *testing.T) {
	calls := 0
	f, c := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if err := c.Get(context.Background(), Account, GroupHeavy, nil); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(f.slept) != 1 || f.slept[0] < 7*time.Second || f.slept[0] > 9*time.Second {
		t.Fatalf("calls = %d, slept = %v", calls, f.slept)
	}
}

func TestExhaustedWindowWaitsBeforeTheNextCall(t *testing.T) {
	f, c := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Rate-Limit-Group", "heavy")
		w.Header().Set("X-Rate-Limit-Remaining", "0")
		w.Header().Set("X-Rate-Limit-Window", "30")
		_, _ = w.Write([]byte(`{}`))
	})
	ctx := context.Background()
	if err := c.Get(ctx, Account, GroupHeavy, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.slept) != 0 {
		t.Fatalf("slept before the limit was known: %v", f.slept)
	}
	if err := c.Get(ctx, Account, GroupLight, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.slept) != 0 {
		t.Fatalf("a different group should not wait: %v", f.slept)
	}
	if err := c.Get(ctx, Account, GroupHeavy, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.slept) != 1 || f.slept[0] < 29*time.Second {
		t.Fatalf("slept = %v, want about 30s", f.slept)
	}
}

func TestServerErrorsRetryOnlyIdempotentCalls(t *testing.T) {
	calls := map[string]int{}
	_, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		calls[r.Method]++
		if calls[r.Method] < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	if err := c.Get(context.Background(), Account, GroupLight, nil); err != nil {
		t.Fatal(err)
	}
	if calls["GET"] != 3 {
		t.Fatalf("GET calls = %d", calls["GET"])
	}
	err := c.Post(context.Background(), Account+"/extension", GroupMedium, map[string]string{"a": "b"}, nil)
	if err == nil || calls["POST"] != 1 {
		t.Fatalf("POST err = %v, calls = %d", err, calls["POST"])
	}
}

func TestErrorsCarryTheRingCentralCode(t *testing.T) {
	_, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errorCode":"CMN-102","message":"Resource for parameter [id] is not found"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"errorCode":"CMN-408","message":"user needs to have [ReadUserRoles] permission"}]}`))
	})
	err := c.Get(context.Background(), Account+"/user-role", GroupMedium, nil)
	if !IsForbidden(err) || IsNotFound(err) || !strings.Contains(err.Error(), "CMN-408 user needs to have [ReadUserRoles] permission") {
		t.Fatalf("err = %v", err)
	}
	if err := c.Get(context.Background(), Account+"/missing", GroupLight, nil); !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestListFollowsNextPageLinksOnTheConfiguredHost(t *testing.T) {
	var queries []string
	_, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		switch r.URL.Query().Get("page") {
		case "":
			_, _ = w.Write([]byte(`{"records":[{"id":1},{"id":"2"}],"navigation":{"nextPage":{"uri":"https://elsewhere.example.com` +
				r.URL.Path + `?page=2&perPage=2"}}}`))
		case "2":
			_, _ = w.Write([]byte(`{"records":[{"id":3}],"paging":{"page":2,"totalPages":3}}`))
		default:
			_, _ = w.Write([]byte(`{"records":[{"id":4}],"paging":{"page":3,"totalPages":3}}`))
		}
	})
	got, err := List[Ref](context.Background(), c, Account+"/extension?type=User", GroupMedium, 2)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := json.Marshal(got)
	if string(ids) != `[{"id":"1"},{"id":"2"},{"id":"3"},{"id":"4"}]` {
		t.Fatalf("records = %s", ids)
	}
	if len(queries) != 3 || queries[0] != "perPage=2&type=User" || !strings.Contains(queries[2], "page=3") {
		t.Fatalf("queries = %v", queries)
	}
}

func TestCancelledContextStopsWaiting(t *testing.T) {
	_, c := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	c.sleep = sleepContext
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := c.Get(ctx, Account, GroupLight, nil); err == nil {
		t.Fatal("expected the context error")
	}
}
