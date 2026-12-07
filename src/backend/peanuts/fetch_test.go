package peanuts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const remoteList = `{"app_version":"9.9","games":[{"title_id":"0100aaaaaaaa0000","name":"Remote Game","builds":[{"number":1}]}]}`

func TestFetchListRemoteThenCacheThenSnapshot(t *testing.T) {
	status := http.StatusOK
	body := remoteList
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	dir := t.TempDir()

	l, origin, err := FetchList(context.Background(), FetchOptions{URL: srv.URL, CacheDir: dir})
	if err != nil || origin != OriginRemote || l.AppVersion != "9.9" {
		t.Fatalf("remote: %v %s %+v", err, origin, l)
	}
	if _, err := os.Stat(filepath.Join(dir, CacheFileName)); err != nil {
		t.Fatal("cache not written")
	}
	// second success replaces the existing cache
	if _, origin, err = FetchList(context.Background(), FetchOptions{URL: srv.URL, CacheDir: dir}); err != nil || origin != OriginRemote {
		t.Fatal(err)
	}

	status = http.StatusInternalServerError
	l, origin, err = FetchList(context.Background(), FetchOptions{URL: srv.URL, CacheDir: dir})
	if err == nil || origin != OriginCache || l.AppVersion != "9.9" || !strings.Contains(err.Error(), "500") {
		t.Fatalf("cache fallback: %v %s", err, origin)
	}

	status, body = http.StatusOK, "not json"
	l, origin, err = FetchList(context.Background(), FetchOptions{URL: srv.URL})
	if err == nil || origin != OriginSnapshot || l == nil || len(l.Entries) == 0 {
		t.Fatalf("snapshot fallback: %v %s", err, origin)
	}

	body = strings.Repeat(" ", maxListBytes+2)
	if _, origin, err = FetchList(context.Background(), FetchOptions{URL: srv.URL}); err == nil || !strings.Contains(err.Error(), "too large") || origin != OriginSnapshot {
		t.Fatalf("too large: %v", err)
	}
}

func TestFetchListBadInputs(t *testing.T) {
	for _, u := range []string{"ftp://x/y", "::", "http://"} {
		if _, origin, err := FetchList(nil, FetchOptions{URL: u}); err == nil || origin != OriginSnapshot { //nolint:staticcheck
			t.Errorf("%s: %v %s", u, err, origin)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer srv.Close()
	if _, _, err := FetchList(context.Background(), FetchOptions{URL: srv.URL, Timeout: 20 * time.Millisecond, Client: srv.Client()}); err == nil {
		t.Error("timeout not reported")
	}
	// cache dir that cannot be written: list still returned
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(remoteList)) }))
	defer okSrv.Close()
	l, origin, err := FetchList(context.Background(), FetchOptions{URL: okSrv.URL, CacheDir: filepath.Join(t.TempDir(), "missing")})
	if l == nil || origin != OriginRemote || err == nil || !strings.Contains(err.Error(), "not cached") {
		t.Errorf("%v %s", err, origin)
	}
	if _, err := LoadCache(""); err == nil {
		t.Error("empty cache dir")
	}
}

func TestLoadList(t *testing.T) {
	l, origin, note := LoadList(context.Background(), false, FetchOptions{URL: "http://127.0.0.1:1/never"})
	if l == nil || origin != OriginSnapshot || note != "" {
		t.Fatalf("offline: %s %s", origin, note)
	}
	l, origin, note = LoadList(context.Background(), true, FetchOptions{URL: "ftp://bad"})
	if l == nil || origin != OriginSnapshot || note == "" {
		t.Fatalf("refresh fallback: %s %s", origin, note)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(remoteList)) }))
	defer srv.Close()
	if _, origin, note = LoadList(context.Background(), true, FetchOptions{URL: srv.URL}); origin != OriginRemote || note != "" {
		t.Fatalf("refresh: %s %s", origin, note)
	}
}
