package hn

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := NewClient(Config{
		BaseURL:     srv.URL,
		MaxAttempts: 1,
		RetryDelay:  time.Nanosecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestItemDecodesAndCaches(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /item/8863.json", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if got := r.Header.Get("User-Agent"); got != userAgent {
			t.Errorf("User-Agent = %q, want %q", got, userAgent)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":8863,"by":"dhouston","type":"story","time":1175714200,"title":"Dropbox","url":"https://www.getdropbox.com/x","score":104,"descendants":71,"kids":[9224,8917]}`))
	})
	now := time.Unix(1_000, 0)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := NewClient(Config{BaseURL: srv.URL, MaxAttempts: 1, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}

	it, err := c.Item(t.Context(), 8863)
	if err != nil {
		t.Fatal(err)
	}
	if it.ID != 8863 || it.Title != "Dropbox" || it.Domain() != "getdropbox.com" {
		t.Fatalf("Item = %+v", it)
	}
	if len(it.Kids) != 2 || it.Kids[0] != 9224 || it.Descendants != 71 {
		t.Fatalf("Kids = %v, Descendants = %d", it.Kids, it.Descendants)
	}

	now = now.Add(9 * time.Minute)
	if _, err := c.Item(t.Context(), 8863); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP hits = %d, want 1 while cached", hits.Load())
	}

	now = now.Add(2 * time.Minute)
	if _, err := c.Item(t.Context(), 8863); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits = %d, want 2 after expiry", hits.Load())
	}
}

func TestFeedAndFresh(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /topstories.json", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[1,2,3,4]`))
	})
	mux.HandleFunc("GET /newstories.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`null`))
	})
	c := testClient(t, mux)

	ids, err := c.Feed(t.Context(), FeedTop)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 4 || ids[0] != 1 || ids[3] != 4 {
		t.Fatalf("ids = %v", ids)
	}
	if _, err := c.Feed(t.Context(), FeedTop); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP hits = %d, want 1", hits.Load())
	}
	if _, err := c.FeedFresh(t.Context(), FeedTop); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("HTTP hits = %d, want 2 after fresh call", hits.Load())
	}

	empty, err := c.Feed(t.Context(), FeedNew)
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("null feed = %#v, want an empty non-nil slice", empty)
	}
	if _, err := c.Feed(t.Context(), Feed("nope")); err == nil {
		t.Fatal("unknown feed succeeded")
	}
}

func TestSingleflightSharesOneRequest(t *testing.T) {
	var hits atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /item/42.json", func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(started)
		}
		<-release
		_, _ = w.Write([]byte(`{"id":42,"type":"story","title":"Concurrent"}`))
	})
	c := testClient(t, mux)

	const callers = 12
	start := make(chan struct{})
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			it, err := c.Item(t.Context(), 42)
			if err == nil && it.ID != 42 {
				err = errors.New("wrong item")
			}
			errs <- err
		})
	}
	close(start)
	<-started
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP hits = %d, want 1", hits.Load())
	}
}

func TestRetriesTransientFailure(t *testing.T) {
	var hits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /item/7.json", func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "try later", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"id":7,"type":"story","title":"Retried"}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := NewClient(Config{BaseURL: srv.URL, MaxAttempts: 2, RetryDelay: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	it, err := c.Item(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if it.Title != "Retried" || hits.Load() != 2 {
		t.Fatalf("Item = %+v, hits = %d", it, hits.Load())
	}
}

func TestNotFoundAndHTTPError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /item/1.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`null`))
	})
	mux.HandleFunc("GET /item/2.json", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone missing", http.StatusNotFound)
	})
	mux.HandleFunc("GET /item/3.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":`))
	})
	c := testClient(t, mux)

	if _, err := c.Item(t.Context(), 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("null item error = %v, want ErrNotFound", err)
	}
	_, err := c.Item(t.Context(), 2)
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusNotFound {
		t.Fatalf("HTTP error = %v", err)
	}
	if _, err := c.Item(t.Context(), 3); err == nil {
		t.Fatal("malformed JSON decoded without an error")
	}
	if _, err := c.Item(t.Context(), 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("id 0 error = %v, want ErrNotFound", err)
	}
}

func TestRequestHonorsCancellation(t *testing.T) {
	started := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /item/5.json", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})
	c := testClient(t, mux)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.Item(ctx, 5)
		done <- err
	}()
	<-started
	cancel()
	err := <-done
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestUser(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /user/pg.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"pg","karma":157000,"created":1160418111,"about":"bug fixer"}`))
	})
	mux.HandleFunc("GET /user/nobody.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`null`))
	})
	c := testClient(t, mux)
	u, err := c.User(t.Context(), "pg")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != "pg" || u.Karma != 157000 {
		t.Fatalf("User = %+v", u)
	}
	if _, err := c.User(t.Context(), "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user error = %v", err)
	}
	if _, err := c.User(t.Context(), " "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("blank user error = %v", err)
	}
}
