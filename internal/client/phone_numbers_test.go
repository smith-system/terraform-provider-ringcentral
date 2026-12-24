package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func numbersFake(t *testing.T, lists, patches *atomic.Int32, failPatch bool) *Client {
	t.Helper()
	_, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/phone-numbers"):
			lists.Add(1)
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`{"records":[{"id":"7003","phoneNumber":"+15555550103","usageType":"Inventory"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"records":[
				{"id":"7001","phoneNumber":"+15555550101","usageType":"DirectNumber","type":"VoiceFax","extension":{"id":"1001"}},
				{"id":"7002","phoneNumber":"+15555550102","usageType":"Inventory","type":"VoiceFax"}],
				"paging":{"page":1,"totalPages":2}}`))
		case r.Method == http.MethodPatch:
			patches.Add(1)
			if failPatch {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errorCode":"CMN-101","message":"Parameter [extension.id] value is invalid"}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"7002","phoneNumber":"+15555550102"}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/phone-number/7001"):
			_, _ = w.Write([]byte(`{"id":7001,"phoneNumber":"+15555550101","usageType":"DirectNumber","extension":{"id":1002}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errorCode":"CMN-102","message":"Resource for parameter [id] is not found"}`))
		}
	})
	return c
}

func TestPhoneNumbersAreListedOnceForParallelReaders(t *testing.T) {
	var lists, patches atomic.Int32
	c := numbersFake(t, &lists, &patches, false)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := []string{"7001", "7002", "7003", "9999"}[i%4]
			n, err := c.PhoneNumber(context.Background(), id)
			if err != nil || (n == nil) != (id == "9999") {
				t.Errorf("PhoneNumber(%s) = %v, %v", id, n, err)
			}
		}()
	}
	wg.Wait()
	all, err := c.PhoneNumbers(context.Background())
	if err != nil || len(all) != 3 {
		t.Fatalf("PhoneNumbers = %d records, %v", len(all), err)
	}
	if got := lists.Load(); got != 2 {
		t.Fatalf("list requests = %d, want 2 (one per page)", got)
	}
	all[0].Extension.ID = "changed"
	if n, _ := c.PhoneNumber(context.Background(), "7001"); n.Extension.ID != "1001" {
		t.Fatalf("callers can change the shared list: %v", n.Extension)
	}
}

func TestAssignPhoneNumberUpdatesTheSharedList(t *testing.T) {
	var lists, patches atomic.Int32
	c := numbersFake(t, &lists, &patches, false)
	ctx := context.Background()
	if _, err := c.PhoneNumber(ctx, "7002"); err != nil {
		t.Fatal(err)
	}
	body := PhoneNumberAssignment{UsageType: "DirectNumber", Extension: &Ref{ID: "1002"}}
	got, err := c.AssignPhoneNumber(ctx, "7002", body)
	if err != nil {
		t.Fatal(err)
	}
	cached, _ := c.PhoneNumber(ctx, "7002")
	for name, n := range map[string]*PhoneNumber{"returned": got, "cached": cached} {
		text, _ := json.Marshal(n)
		want := `{"id":"7002","phoneNumber":"+15555550102","type":"VoiceFax","usageType":"DirectNumber","extension":{"id":"1002"}}`
		if string(text) != want {
			t.Fatalf("%s record = %s", name, text)
		}
	}
	if lists.Load() != 2 || patches.Load() != 1 {
		t.Fatalf("lists = %d, patches = %d", lists.Load(), patches.Load())
	}
}

func TestFailedAssignForgetsTheSharedList(t *testing.T) {
	var lists, patches atomic.Int32
	c := numbersFake(t, &lists, &patches, true)
	ctx := context.Background()
	if _, err := c.PhoneNumber(ctx, "7002"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AssignPhoneNumber(ctx, "7002", PhoneNumberAssignment{UsageType: "DirectNumber", Extension: &Ref{ID: "nope"}}); err == nil {
		t.Fatal("expected the assign error")
	}
	if _, err := c.PhoneNumber(ctx, "7002"); err != nil {
		t.Fatal(err)
	}
	if got := lists.Load(); got != 4 {
		t.Fatalf("list requests = %d, want 4 (the list is read again after a failed write)", got)
	}
}

func TestFreshPhoneNumberBypassesTheSharedList(t *testing.T) {
	var lists, patches atomic.Int32
	c := numbersFake(t, &lists, &patches, false)
	ctx := context.Background()
	fresh, err := c.FreshPhoneNumber(ctx, "7001")
	if err != nil || fresh == nil || fresh.Extension.ID != "1002" {
		t.Fatalf("fresh = %v, %v", fresh, err)
	}
	if unknown, err := c.FreshPhoneNumber(ctx, "7002"); err != nil || unknown != nil {
		t.Fatalf("a number the single read does not know = %v, %v", unknown, err)
	}
	if lists.Load() != 0 {
		t.Fatalf("list requests = %d, want 0", lists.Load())
	}
}
