package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHitCounterLimits(t *testing.T) {
	var h hitCounter
	now := time.Unix(86400*20000, 0)
	for range hitsPerMinute + 50 {
		h.add("203.0.113.1", now)
	}
	if got := h.count(); got != hitsPerMinute {
		t.Fatalf("after a burst: total = %d, want %d", got, hitsPerMinute)
	}
	if got := h.add("203.0.113.2", now); got != hitsPerMinute+1 {
		t.Errorf("another address should still count, total = %d", got)
	}
	if got := h.add("203.0.113.1", now.Add(time.Minute)); got != hitsPerMinute+2 {
		t.Errorf("a new minute should count again, total = %d", got)
	}

	h = hitCounter{}
	for i := range hitsPerDay + 500 {
		h.add("2001:db8::1", now.Add(time.Duration(i/500)*time.Minute))
	}
	if got := h.count(); got != hitsPerDay {
		t.Errorf("daily limit: total = %d, want %d", got, hitsPerDay)
	}
	if got := h.add("2001:db8::2", now.Add(time.Hour)); got != hitsPerDay {
		t.Errorf("same IPv6 /64 should share the limit, total = %d", got)
	}
	if got := h.add("2001:db8::1", now.Add(24*time.Hour)); got != hitsPerDay+1 {
		t.Errorf("a new day should count again, total = %d", got)
	}
}

func TestHitCounterPersists(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hits")
	var a, b, bad hitCounter
	if err := a.load(file); err != nil {
		t.Fatalf("missing file should start at 0: %v", err)
	}
	a.add("203.0.113.1", time.Now())
	a.add("203.0.113.1", time.Now())
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	if err := b.load(file); err != nil || b.count() != 2 {
		t.Fatalf("reloaded total = %d, err = %v, want 2", b.count(), err)
	}

	os.WriteFile(file, []byte("garbage"), 0o600)
	if err := bad.load(file); err == nil {
		t.Fatal("expected an error for a corrupt file")
	}
	bad.add("203.0.113.1", time.Now())
	bad.save()
	if raw, _ := os.ReadFile(file); string(raw) != "garbage" {
		t.Errorf("corrupt file was overwritten with %q", raw)
	}
}

func TestHitsRoute(t *testing.T) {
	srv := httptest.NewServer(newMux())
	defer srv.Close()
	do := func(method, site string) (int, string, string) {
		req, _ := http.NewRequest(method, srv.URL+"/hits", nil)
		req.Header.Set("Sec-Fetch-Site", site)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body), res.Header.Get("Cache-Control")
	}
	_, before, _ := do("GET", "same-origin")
	if code, _, _ := do("POST", "cross-site"); code != http.StatusForbidden {
		t.Errorf("cross-site POST = %d, want 403", code)
	}
	code, after, cc := do("POST", "same-origin")
	if code != 200 || after == before || cc != "no-store" {
		t.Errorf("POST = %d %q (was %q), Cache-Control %q", code, after, before, cc)
	}
	if _, got, _ := do("GET", "same-origin"); got != after {
		t.Errorf("GET = %q, want %q", got, after)
	}
}
