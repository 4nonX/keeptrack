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
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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
	server *Server
}

func (c *client) do(method, path string, in any) (int, map[string]any) {
	c.t.Helper()
	code, answer := c.raw(method, path, in)
	out := map[string]any{}
	json.Unmarshal([]byte(answer), &out)
	return code, out
}

func (c *client) raw(method, path string, in any) (int, string) {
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
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp.StatusCode, string(answer)
}

func setup(t *testing.T) *client {
	t.Helper()
	c, _ := setupWithDB(t)
	return c
}

func setupWithDB(t *testing.T) (*client, *pgxpool.Pool) {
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
	server := New(db, lib, m, art, b, web, Downloads{Unpack: packed("zip"), Install: packed("xpi")}, "test")
	srv := httptest.NewServer(server.Handler())
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: srv.URL, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}, server: server}, db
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
	code, err := c.server.SetupCode(t.Context())
	if err != nil || !regexp.MustCompile(`^([A-Z2-7]{4}-){2}[A-Z2-7]{4}$`).MatchString(code) {
		t.Fatalf("setup code %q, %v", code, err)
	}
	want(400, "POST", "/api/v1/setup", map[string]string{"username": "eve", "password": "correct horse"})
	want(400, "POST", "/api/v1/setup", map[string]string{"username": "eve", "password": "correct horse", "code": "AAAA-AAAA-AAAA"})
	if out := want(200, "GET", "/api/v1/status", nil); out["setup_required"] != true || out["signed_in"] != false {
		t.Fatalf("a wrong code changed something: %v", out)
	}
	want(200, "POST", "/api/v1/setup", map[string]string{"username": "sam", "password": "correct horse", "code": " " + strings.ToLower(strings.ReplaceAll(code, "-", " "))})
	want(400, "POST", "/api/v1/setup", map[string]string{"username": "eve", "password": "correct horse", "code": code})
	if out := want(200, "GET", "/api/v1/status", nil); out["setup_required"] != false || out["signed_in"] != true {
		t.Fatalf("the account was not created: %v", out)
	}
	if again, err := c.server.SetupCode(t.Context()); again != "" || err != nil {
		t.Fatalf("a server with an account offers the code %q, %v", again, err)
	}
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

func TestSetupCodeCannotBeGuessed(t *testing.T) {
	c := setup(t)
	code, err := c.server.SetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if other := newSetupCode(); other == code {
		t.Fatal("two servers share a code")
	}
	try := func(code string) int {
		got, _ := c.do("POST", "/api/v1/setup", map[string]string{"username": "eve", "password": "correct horse", "code": code})
		return got
	}
	for range 10 {
		if got := try("AAAA-AAAA-AAAA"); got != 400 {
			t.Fatalf("a wrong code: got %d, want 400", got)
		}
	}
	if got := try(code); got != 429 {
		t.Fatalf("the eleventh try: got %d, want 429", got)
	}
	c.server.setups.reset("127.0.0.1")
	if got := try(code); got != 200 {
		t.Fatalf("the right code after the wait: got %d, want 200", got)
	}
}

func TestPages(t *testing.T) {
	c := setup(t)
	for path, code := range map[string]int{"/": 200, "/item/some-id": 200, "/assets/a.js": 200, "/assets/gone.js": 404, "/covers/x.png": 404, "/healthz": 200, "/keeptrack-extension.zip": 200, "/keeptrack-extension.xpi": 200, "/api/v1/nope": 404, "/api": 404} {
		if got, _ := c.do("GET", path, nil); got != code {
			t.Errorf("%s: got %d, want %d", path, got, code)
		}
	}
}

// packed stands in for the extension, and holds the address it was packed for.
func packed(kind string) func(string) ([]byte, error) {
	return func(server string) ([]byte, error) { return []byte(kind + " for " + server), nil }
}

func TestExtensionKnowsItsServer(t *testing.T) {
	c := setup(t)
	for _, tc := range []struct{ path, proto, want string }{
		{"/keeptrack-extension.zip", "", "zip for http://films.example"},
		{"/keeptrack-extension.xpi", "https", "xpi for https://films.example"},
	} {
		req, err := http.NewRequest(http.MethodGet, c.base+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "films.example"
		req.Header.Set("X-Forwarded-Proto", tc.proto)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || string(got) != tc.want || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %q %v %v", tc.path, got, res.Header, err)
		}
	}
}
