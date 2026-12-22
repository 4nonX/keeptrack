package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"keeptrack/internal/covers"
	"keeptrack/internal/fakes"
	"keeptrack/internal/fetch"
	"keeptrack/internal/library"
	"keeptrack/internal/meta"
	"keeptrack/internal/store"
	"keeptrack/internal/trackers"
)

type client struct {
	t      *testing.T
	base   string
	http   *http.Client
	bearer string
	origin string
}

func (c *client) do(method, path string, in any) (int, map[string]any) {
	c.t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, body)
	req.Header.Set("Content-Type", "application/json")
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func setup(t *testing.T) *client {
	t.Helper()
	dsn := os.Getenv("KEEPTRACK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("KEEPTRACK_TEST_DATABASE_URL is not set")
	}
	// Packages are tested at the same time, so this one works in a schema of its own.
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	ctx := context.Background()
	base, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := base.Exec(ctx, `DROP SCHEMA IF EXISTS api_test CASCADE; CREATE SCHEMA api_test`); err != nil {
		t.Fatal(err)
	}
	base.Close()
	db, err := store.Open(ctx, dsn+sep+"search_path=api_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	art, err := covers.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fakes.New()
	t.Cleanup(f.Close)
	m := meta.New(f.Config())
	b := NewBroker()
	lib := library.New(db, m, fetch.New(true), art, trackers.New(f.Trackers(), m), b.Publish)
	web := fstest.MapFS{"index.html": {Data: []byte("<title>app</title>")}, "assets/a.js": {Data: []byte("1")}}
	srv := httptest.NewServer(New(db, lib, m, art, b, web, Downloads{Unpack: []byte("zip"), Install: []byte("xpi")}, "test").Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: srv.URL, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

func TestAccountsAndAccess(t *testing.T) {
	c := setup(t)
	want := func(code int, method, path string, in any) map[string]any {
		t.Helper()
		got, out := c.do(method, path, in)
		if got != code {
			t.Fatalf("%s %s: got %d %v, want %d", method, path, got, out, code)
		}
		return out
	}
	want(401, "GET", "/api/v1/items", nil)
	want(400, "POST", "/api/v1/setup", map[string]string{"username": "sam", "password": "short"})
	want(200, "POST", "/api/v1/setup", map[string]string{"username": "sam", "password": "correct horse"})
	want(400, "POST", "/api/v1/setup", map[string]string{"username": "eve", "password": "correct horse"})
	out := want(200, "POST", "/api/v1/capture", map[string]any{"mode": "save", "page": map[string]string{"url": "https://shows.example/dark", "title": "Dark S01E02"}})
	id := out["item"].(map[string]any)["id"].(string)
	want(200, "GET", "/api/v1/items/"+id, nil)
	want(404, "GET", "/api/v1/items/not-an-id", nil)
	want(400, "PATCH", "/api/v1/items/"+id, map[string]any{"rating": 11})
	want(400, "POST", "/api/v1/items", map[string]string{"url": "javascript:alert(1)"})

	// Another site can't use the signed-in browser.
	c.origin = "https://evil.example"
	want(403, "DELETE", "/api/v1/items/"+id, nil)
	c.origin = ""

	// The extension can use the library but not the account.
	token := want(200, "POST", "/api/v1/tokens", map[string]string{"name": "laptop"})["token"].(string)
	jar := c.http.Jar
	c.http.Jar, c.bearer, c.origin = nil, token, "chrome-extension://abc"
	want(200, "GET", "/api/v1/items/"+id, nil)
	want(200, "POST", "/api/v1/items/"+id+"/advance", map[string]int{"delta": 1})
	want(403, "GET", "/api/v1/tokens", nil)
	want(403, "GET", "/api/v1/export", nil)
	want(403, "GET", "/api/v1/connections", nil)
	want(404, "GET", "/api/v1/handoffs/letterboxd/films", nil) // nobody follows a profile yet
	want(404, "GET", "/api/v1/handoffs/letterboxd/passwords", nil)
	want(403, "DELETE", "/api/v1/handoffs/letterboxd/films", nil)
	want(403, "POST", "/api/v1/connections/letterboxd", map[string]string{"profile": "sam"})
	want(403, "POST", "/api/v1/password", map[string]string{"current": "correct horse", "new": "another one"})
	c.bearer = "wrong"
	want(401, "GET", "/api/v1/items/"+id, nil)
	c.http.Jar, c.bearer, c.origin = jar, "", ""

	want(400, "POST", "/api/v1/connections/trakt", map[string]string{"client_id": "trakt-client"})
	want(404, "POST", "/api/v1/connections/elsewhere", map[string]string{"client_id": "x"})
	want(400, "GET", "/api/v1/export/letterboxd", nil)
	want(404, "GET", "/api/v1/export/passwords", nil)

	want(200, "POST", "/api/v1/logout", nil)
	want(401, "GET", "/api/v1/items", nil)
	for range 10 {
		want(401, "POST", "/api/v1/login", map[string]string{"username": "sam", "password": "wrong"})
	}
	want(429, "POST", "/api/v1/login", map[string]string{"username": "sam", "password": "correct horse"})
}

func TestPages(t *testing.T) {
	c := setup(t)
	for path, code := range map[string]int{"/": 200, "/item/some-id": 200, "/assets/a.js": 200, "/assets/gone.js": 404, "/covers/x.png": 404, "/healthz": 200, "/keeptrack-extension.zip": 200, "/keeptrack-extension.xpi": 200, "/api/v1/nope": 404, "/api": 404} {
		if got, _ := c.do("GET", path, nil); got != code {
			t.Errorf("%s: got %d, want %d", path, got, code)
		}
	}
}
