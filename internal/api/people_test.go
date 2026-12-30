package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// as returns a second browser on the same server, without a login.
func (c *client) as() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: c.t, base: c.base, http: &http.Client{Jar: jar, Timeout: 20 * time.Second}}
}

func (c *client) want(code int, method, path string, in any) map[string]any {
	c.t.Helper()
	got, out := c.do(method, path, in)
	if got != code {
		c.t.Fatalf("%s %s: got %d %v, want %d", method, path, got, out, code)
	}
	return out
}

type object = map[string]any

// rowsOf returns every row that belongs to a person, from every table that has such rows.
func rowsOf(t *testing.T, db querier, id string) string {
	t.Helper()
	var all strings.Builder
	for _, q := range []string{
		`SELECT to_jsonb(t)::text FROM people t WHERE id=$1`,
		`SELECT to_jsonb(t)::text FROM sessions t WHERE person_id=$1 ORDER BY 1`,
		`SELECT (to_jsonb(t) - 'last_used_at')::text FROM api_tokens t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM items t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM episodes t WHERE item_id IN (SELECT id FROM items WHERE person_id=$1) ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM links t WHERE item_id IN (SELECT id FROM items WHERE person_id=$1) ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM history t WHERE item_id IN (SELECT id FROM items WHERE person_id=$1) ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM aliases t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM site_rules t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM look t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM pages t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM connections t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM sync_state t WHERE person_id=$1 ORDER BY 1`,
		`SELECT to_jsonb(t)::text FROM handoffs t WHERE person_id=$1 ORDER BY 1`,
	} {
		rows, err := db.Query(context.Background(), q, id)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString(strings.Join(lines, "\n") + "\n")
	}
	return all.String()
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Every address of the server is called by one person with the ids of another one.
// A new address fails this test until it is listed here.
func TestNoAddressReachesAnotherLibrary(t *testing.T) {
	sam, db := setupWithDB(t)
	ctx := context.Background()
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	sam.want(200, "POST", "/api/v1/people", object{"username": "alex", "password": "battery staple"})
	page := object{"url": "https://shows.example/dark", "title": "Darkmarker S01E02"}
	item := sam.want(200, "POST", "/api/v1/capture", object{"mode": "watched", "page": page})["item"].(object)["id"].(string)
	viewing := sam.want(200, "GET", "/api/v1/items/"+item, nil)["history"].([]any)[0].(object)["id"].(string)
	sam.want(200, "PATCH", "/api/v1/items/"+item, object{"notes": "privatemarker"})
	sam.want(200, "PUT", "/api/v1/site-rules", object{"site": "marker.example", "title_selector": "h1"})
	sam.want(200, "PUT", "/api/v1/look", object{"css": "a{content:'cssmarker'}"})
	if code, _ := sam.do("POST", "/api/v1/pages", object{"name": "Pagemarker"}); code != 200 {
		t.Fatal(code)
	}
	var samPage string
	if err := db.QueryRow(ctx, `SELECT p->>'id' FROM pages, jsonb_array_elements(data) p WHERE p ? 'name'`).Scan(&samPage); err != nil {
		t.Fatal(err)
	}
	if code, _ := sam.do("POST", "/api/v1/connections/goodreads", object{"profile": "42", "push": true}); code != 200 {
		t.Fatal(code)
	}
	sam.want(200, "POST", "/api/v1/tokens", object{"name": "tokenmarker"})
	var samID, link, token, cover string
	if err := db.QueryRow(ctx, `UPDATE items SET cover=repeat('a', 40) || '.png' WHERE id=$1 RETURNING person_id::text, cover`, item).Scan(&samID, &cover); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT (SELECT id::text FROM links), (SELECT id::text FROM api_tokens)`).Scan(&link, &token); err != nil {
		t.Fatal(err)
	}

	alex := sam.as()
	alex.want(200, "POST", "/api/v1/login", object{"username": "Alex", "password": "battery staple"})
	bearer := alex.want(200, "POST", "/api/v1/tokens", object{"name": "phone"})["token"].(string)
	own := alex.want(200, "POST", "/api/v1/capture", object{"mode": "save", "page": object{"url": "https://own.example/a", "title": "Own page"}})["item"].(object)["id"].(string)

	backup := object{"app": "keeptrack", "version": 1, "tables": object{"items": []object{}}}
	type call struct {
		code int
		path string
		body any
	}
	calls := map[string][]call{
		"GET /status":                          {{200, "/status", nil}},
		"POST /setup":                          {{400, "/setup", object{"username": "eve", "password": "correct horse"}}},
		"POST /login":                          {{401, "/login", object{"username": "sam", "password": "battery staple"}}},
		"POST /password":                       {{400, "/password", object{"current": "correct horse", "new": "something else"}}, {200, "/password", object{"current": "battery staple", "new": "battery staples"}}},
		"GET /people":                          {{403, "/people", nil}},
		"POST /people":                         {{403, "/people", object{"username": "eve", "password": "correct horse"}}},
		"DELETE /people/{id}":                  {{403, "/people/" + samID, nil}},
		"GET /items":                           {{200, "/items", nil}},
		"POST /items":                          {{200, "/items", object{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}}, {200, "/items", object{"provider": "tvmaze", "id": "17861", "tags": []string{"Pagemarker"}}}},
		"GET /items/{id}":                      {{404, "/items/" + item, nil}},
		"PATCH /items/{id}":                    {{404, "/items/" + item, object{"rating": 1}}},
		"DELETE /items/{id}":                   {{404, "/items/" + item, nil}},
		"POST /items/{id}/advance":             {{404, "/items/" + item + "/advance", object{"delta": 1}}},
		"POST /items/{id}/match":               {{404, "/items/" + item + "/match", object{"provider": "tvmaze", "id": "17861"}}},
		"POST /items/{id}/refresh":             {{404, "/items/" + item + "/refresh", nil}},
		"POST /items/{id}/merge":               {{404, "/items/" + item + "/merge", object{"into": own}}, {404, "/items/" + own + "/merge", object{"into": item}}},
		"POST /items/{id}/cover":               {{404, "/items/" + item + "/cover", object{"url": "http://127.0.0.1:1/x.png"}}},
		"POST /items/{id}/links":               {{404, "/items/" + item + "/links", object{"url": "https://other.example/"}}},
		"DELETE /items/{id}/links/{link}":      {{404, "/items/" + item + "/links/" + link, nil}, {404, "/items/" + own + "/links/" + link, nil}},
		"POST /items/{id}/rewatch":             {{404, "/items/" + item + "/rewatch", nil}},
		"DELETE /items/{id}/rewatch":           {{404, "/items/" + item + "/rewatch", nil}},
		"POST /items/{id}/history":             {{404, "/items/" + item + "/history", object{"season": 1, "episode": 1}}},
		"DELETE /items/{id}/history/{viewing}": {{404, "/items/" + item + "/history/" + viewing, nil}, {404, "/items/" + own + "/history/" + viewing, nil}},
		"POST /items/{id}/versions":            {{404, "/items/" + item + "/versions", object{"version": "Extended"}}},
		"DELETE /items/{id}/numbering/{rule}":  {{404, "/items/" + item + "/numbering/" + viewing, nil}},
		"GET /search":                          {{200, "/search?q=dark&kind=tv", nil}},
		"POST /preview":                        {{200, "/preview", page}},
		"POST /capture":                        {{404, "/capture", object{"mode": "save", "item_id": item, "page": page}}, {200, "/capture", object{"mode": "auto", "position": 60, "duration": 1400, "page": page}}},
		"GET /sites":                           {{200, "/sites", nil}},
		"GET /site-rules":                      {{200, "/site-rules", nil}},
		"PUT /site-rules":                      {{200, "/site-rules", object{"site": "own.example", "title_selector": "h2"}}},
		"DELETE /site-rules/{site}":            {{404, "/site-rules/marker.example", nil}},
		"POST /import/parse":                   {{200, "/import/parse", object{"text": "https://shows.example/dark | Some page"}}},
		"POST /import/links":                   {{200, "/import/links", object{"entries": []object{{"item_id": own, "page": page}}}}, {404, "/import/links", object{"entries": []object{{"item_id": item, "page": page}}}}},
		"POST /import/anilist":                 {{200, "/import/anilist", object{"username": "sam"}}},
		"POST /import/file":                    {{400, "/import/file?name=x.csv", object{}}},
		"GET /export/{service}":                {{400, "/export/letterboxd", nil}},
		"GET /export":                          {{200, "/export", nil}},
		"POST /restore":                        {{200, "/restore", backup}},
		"GET /connections":                     {{200, "/connections", nil}},
		"POST /connections/{service}":          {{200, "/connections/letterboxd", object{"profile": "sam"}}},
		"POST /connections/{service}/finish":   {{404, "/connections/goodreads/finish", object{"answer": "x"}}},
		"POST /connections/{service}/sync":     {{404, "/connections/goodreads/sync", nil}},
		"PATCH /connections/{service}":         {{404, "/connections/goodreads", object{"push": false}}},
		"DELETE /connections/{service}":        {{404, "/connections/goodreads", nil}},
		"GET /handoffs":                        {{200, "/handoffs", nil}},
		"GET /handoffs/{service}/{list}":       {{404, "/handoffs/goodreads/books", nil}},
		"POST /handoffs/{service}/{list}":      {{404, "/handoffs/goodreads/books", object{"entries": object{item: "x"}}}},
		"DELETE /handoffs/{service}/{list}":    {{404, "/handoffs/goodreads/books", nil}},
		"GET /look":                            {{200, "/look", nil}},
		"PUT /look":                            {{200, "/look", object{"mode": "light"}}},
		"GET /pages":                           {{200, "/pages", nil}},
		"POST /pages":                          {{200, "/pages", object{"name": "Own"}}},
		"PUT /pages":                           {{200, "/pages", object{"order": []string{samPage, "settings"}}}},
		"PATCH /pages/{id}":                    {{400, "/pages/" + samPage, object{"name": "Taken"}}},
		"DELETE /pages/{id}":                   {{400, "/pages/" + samPage, nil}},
		"GET /tokens":                          {{200, "/tokens", nil}},
		"POST /tokens":                         {{200, "/tokens", object{"name": "tablet"}}},
		"GET /tokens/{id}":                     {{404, "/tokens/" + token, nil}},
		"DELETE /tokens/{id}":                  {{404, "/tokens/" + token, nil}},
		"GET /events":                          nil, // see TestNoticesStayWithThePerson
		"POST /logout":                         {{200, "/logout", nil}},
	}
	needs := map[string]access{}
	var patterns []string
	(&Server{}).routes(func(pattern string, need access, _ handler) {
		patterns, needs[pattern] = append(patterns, pattern), need
		if _, listed := calls[pattern]; !listed {
			t.Errorf("%s is missing in this test", pattern)
		}
	})
	if len(patterns) != len(calls) {
		t.Errorf("the server has %d addresses and this test %d", len(patterns), len(calls))
	}

	before := rowsOf(t, db, samID)
	extension := sam.as()
	extension.http.Jar, extension.bearer = nil, bearer
	// The logout comes last and the new password second to last, because both end the session of the test.
	slices.SortStableFunc(patterns, func(a, b string) int {
		late := map[string]int{"POST /password": 1, "POST /logout": 2}
		return late[a] - late[b]
	})
	for _, pattern := range patterns {
		if pattern == "POST /logout" { // the new password disconnected the extension
			extension.bearer = alex.want(200, "POST", "/api/v1/tokens", object{"name": "phone"})["token"].(string)
		}
		method, _, _ := strings.Cut(pattern, " ")
		for _, c := range calls[pattern] {
			who := map[string]*client{"browser": alex}
			if needs[pattern] == member {
				who["extension"] = extension
			} else if needs[pattern] != open {
				if code, _ := extension.do(method, "/api/v1"+c.path, c.body); code != 403 {
					t.Errorf("%s with a connection code: got %d", pattern, code)
				}
			}
			for name, from := range who {
				code, answer := from.raw(method, "/api/v1"+c.path, c.body)
				if code != c.code {
					t.Errorf("%s %s from the %s: got %d %s, want %d", method, c.path, name, code, answer, c.code)
				}
				for _, secret := range []string{"privatemarker", "marker.example", "cssmarker", "tokenmarker", samPage, item, link, samID} {
					// What the request itself said may come back.
					if sent, _ := json.Marshal(c.body); strings.Contains(answer, secret) && !strings.Contains(string(sent), secret) {
						t.Errorf("%s %s from the %s shows sam's %s: %s", method, c.path, name, secret, answer)
					}
				}
			}
			if after := rowsOf(t, db, samID); after != before {
				t.Fatalf("%s %s changed what sam has:\n%s\n%s", method, c.path, before, after)
			}
		}
	}
	alex.want(200, "POST", "/api/v1/login", object{"username": "alex", "password": "battery staples"})
	alex.want(404, "GET", "/covers/"+cover, nil)

	// Taking Alex away ends their sessions and codes at once, and Sam keeps everything.
	var alexID string
	if err := db.QueryRow(ctx, `SELECT id::text FROM people WHERE username='alex'`).Scan(&alexID); err != nil {
		t.Fatal(err)
	}
	sam.want(400, "DELETE", "/api/v1/people/"+samID, nil)
	sam.want(200, "DELETE", "/api/v1/people/"+alexID, nil)
	sam.want(404, "DELETE", "/api/v1/people/"+alexID, nil)
	alex.want(401, "GET", "/api/v1/items", nil)
	extension.want(401, "GET", "/api/v1/items", nil)
	alex.want(401, "POST", "/api/v1/login", object{"username": "alex", "password": "battery staples"})
	if left := strings.TrimSpace(rowsOf(t, db, alexID)); left != "" {
		t.Fatalf("alex left something behind: %s", left)
	}
	if after := rowsOf(t, db, samID); after != before {
		t.Fatal("removing alex changed what sam has")
	}
}

func TestPeople(t *testing.T) {
	sam, _ := setupWithDB(t)
	sam.want(401, "POST", "/api/v1/people", object{"username": "alex", "password": "battery staple"})
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	if s := sam.want(200, "GET", "/api/v1/status", nil); s["username"] != "sam" || s["owner"] != true || s["person"] == "" {
		t.Fatalf("%v", s)
	}
	for _, bad := range []object{{"username": " ", "password": "battery staple"}, {"username": "alex", "password": "short"}, {"username": "SAM", "password": "battery staple"}, {"username": strings.Repeat("x", 101), "password": "battery staple"}} {
		sam.want(400, "POST", "/api/v1/people", bad)
	}
	sam.want(200, "POST", "/api/v1/people", object{"username": " alex ", "password": "battery staple"})
	alex, second := sam.as(), sam.as()
	for _, c := range []*client{alex, second} {
		c.want(200, "POST", "/api/v1/login", object{"username": "alex", "password": "battery staple"})
	}
	if s := alex.want(200, "GET", "/api/v1/status", nil); s["username"] != "alex" || s["owner"] != false {
		t.Fatalf("%v", s)
	}
	if s := sam.as().want(200, "GET", "/api/v1/status", nil); s["username"] != nil || s["person"] != nil {
		t.Fatalf("a stranger learns %v", s)
	}
	// A new password signs out the other devices of that person only.
	alex.want(200, "POST", "/api/v1/password", object{"current": "battery staple", "new": "something else"})
	alex.want(200, "GET", "/api/v1/items", nil)
	second.want(401, "GET", "/api/v1/items", nil)
	sam.want(200, "GET", "/api/v1/items", nil)

	// Signing in with one's own password does not reset the guesses at somebody else's.
	for i := range 11 {
		code, _ := second.do("POST", "/api/v1/login", object{"username": "sam", "password": "guess"})
		if want := map[bool]int{true: 401, false: 429}[i < 10]; code != want {
			t.Fatalf("guess %d: got %d", i+1, code)
		}
		second.want(200, "POST", "/api/v1/login", object{"username": "alex", "password": "something else"})
	}
}

func TestResetPassword(t *testing.T) {
	sam, db := setupWithDB(t)
	ctx := context.Background()
	if _, err := ResetPassword(ctx, db, "", "a new password"); err == nil {
		t.Fatal("there is nobody yet")
	}
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	if name, err := ResetPassword(ctx, db, "", "a new password"); err != nil || name != "sam" {
		t.Fatalf("%q %v", name, err)
	}
	sam.want(200, "POST", "/api/v1/login", object{"username": "sam", "password": "a new password"})
	sam.want(200, "POST", "/api/v1/people", object{"username": "alex", "password": "battery staple"})
	for _, name := range []string{"", "eve"} {
		if _, err := ResetPassword(ctx, db, name, "a new password"); err == nil {
			t.Fatalf("%q was accepted", name)
		}
	}
	if name, err := ResetPassword(ctx, db, "ALEX", "another password"); err != nil || name != "alex" {
		t.Fatalf("%q %v", name, err)
	}
	sam.want(200, "GET", "/api/v1/items", nil)
	sam.as().want(200, "POST", "/api/v1/login", object{"username": "alex", "password": "another password"})
}

func TestNoticesStayWithThePerson(t *testing.T) {
	b := NewBroker()
	sams, stop := b.subscribe("sam")
	defer stop()
	alexs, stopAlex := b.subscribe("alex")
	defer stopAlex()
	b.Publish("sam", "item")
	if got := <-sams; got != "item" || len(alexs) != 0 {
		t.Fatalf("got %q, and alex got %d", got, len(alexs))
	}
	for range 100 { // more than a slow device takes
		b.Publish("sam", "item")
	}
	if len(alexs) != 0 {
		t.Fatal("alex was told about sam's items")
	}
}

// connected returns an extension with a connection code of its own.
func (c *client) connected(name string) *client {
	c.t.Helper()
	extension := c.as()
	extension.http.Jar = nil
	extension.bearer = c.want(200, "POST", "/api/v1/tokens", object{"name": name})["token"].(string)
	extension.want(200, "GET", "/api/v1/items", nil)
	return extension
}

func TestNewPasswordDisconnectsExtensions(t *testing.T) {
	sam, db := setupWithDB(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	sam.want(200, "POST", "/api/v1/people", object{"username": "alex", "password": "battery staple"})
	alex := sam.as()
	alex.want(200, "POST", "/api/v1/login", object{"username": "alex", "password": "battery staple"})
	sams, alexs := sam.connected("laptop"), alex.connected("phone")

	alex.want(400, "POST", "/api/v1/password", object{"current": "a guess", "new": "something else"})
	alexs.want(200, "GET", "/api/v1/items", nil)
	alex.want(200, "POST", "/api/v1/password", object{"current": "battery staple", "new": "something else"})
	alexs.want(401, "GET", "/api/v1/items", nil)
	alexs = alex.connected("phone")

	if _, err := ResetPassword(t.Context(), db, "alex", "another password"); err != nil {
		t.Fatal(err)
	}
	alexs.want(401, "GET", "/api/v1/items", nil)
	sams.want(200, "GET", "/api/v1/items", nil)
}

func TestDisconnectedExtension(t *testing.T) {
	sam, db := setupWithDB(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	laptop, phone := sam.connected("laptop"), sam.connected("phone")
	var id string
	if err := db.QueryRow(t.Context(), `SELECT id::text FROM api_tokens WHERE name='laptop'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	sam.want(200, "DELETE", "/api/v1/tokens/"+id, nil)
	laptop.want(401, "GET", "/api/v1/items", nil)
	phone.want(200, "GET", "/api/v1/items", nil)
}

func TestCodeIsShownAgain(t *testing.T) {
	sam, db := setupWithDB(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	laptop := sam.connected("laptop")
	var id string
	if err := db.QueryRow(t.Context(), `SELECT id::text FROM api_tokens`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	shown := func() any {
		t.Helper()
		return sam.want(200, "GET", "/api/v1/tokens/"+id, nil)["token"]
	}
	if got := shown(); got != laptop.bearer {
		t.Fatalf("got %v, want the code of the laptop", got)
	}
	laptop.want(403, "GET", "/api/v1/tokens/"+id, nil)

	// A code from 1.9 is known as soon as its browser reports, and still works.
	if _, err := db.Exec(t.Context(), `UPDATE api_tokens SET token=NULL`); err != nil {
		t.Fatal(err)
	}
	sam.want(400, "GET", "/api/v1/tokens/"+id, nil)
	laptop.want(200, "GET", "/api/v1/status", nil)
	if got := shown(); got != laptop.bearer {
		t.Fatalf("got %v after the laptop reported", got)
	}

	for _, secret := range []string{"/api/v1/tokens", "/api/v1/export"} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", sam.base+secret, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := sam.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || strings.Contains(string(raw), laptop.bearer) {
			t.Fatalf("%s: status %d, or the code is in it (%v)", secret, res.StatusCode, err)
		}
	}
	sam.want(200, "DELETE", "/api/v1/tokens/"+id, nil)
	sam.want(404, "GET", "/api/v1/tokens/"+id, nil)
}

func TestExpiredSession(t *testing.T) {
	sam, db := setupWithDB(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	sam.want(200, "GET", "/api/v1/items", nil)
	if _, err := db.Exec(t.Context(), `UPDATE sessions SET expires_at=now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	sam.want(401, "GET", "/api/v1/items", nil)
	if s := sam.want(200, "GET", "/api/v1/status", nil); s["signed_in"] != false {
		t.Fatalf("%v", s)
	}
}

func TestHeadOfTheEventStreamEnds(t *testing.T) {
	sam := setup(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	sam.want(200, "HEAD", "/api/v1/events", nil)
	// The next request uses the same connection, so it waits for the one before to end.
	sam.http.Timeout = 5 * time.Second
	sam.want(200, "GET", "/api/v1/items", nil)
	sam.server.broker.mu.Lock()
	defer sam.server.broker.mu.Unlock()
	if n := len(sam.server.broker.subs); n != 0 {
		t.Fatalf("%d devices still listen", n)
	}
}

func TestEventStreamEndsWithItsLogin(t *testing.T) {
	before := beatEvery
	beatEvery = 50 * time.Millisecond
	defer func() { beatEvery = before }()
	sam := setup(t)
	sam.want(200, "POST", "/api/v1/setup", object{"username": "sam", "password": "correct horse", "code": sam.server.setupCode})
	laptop, second := sam.connected("laptop"), sam.as()
	second.want(200, "POST", "/api/v1/login", object{"username": "sam", "password": "correct horse"})
	ended := make(chan string, 3)
	for name, c := range map[string]*client{"extension": laptop, "other browser": second, "this browser": sam} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", c.base+"/api/v1/events", nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		go func() {
			_, _ = io.Copy(io.Discard, resp.Body)
			ended <- name
		}()
	}
	select {
	case name := <-ended:
		t.Fatalf("the stream of the %s ended while it was signed in", name)
	case <-time.After(10 * beatEvery):
	}
	sam.want(200, "POST", "/api/v1/password", object{"current": "correct horse", "new": "something else"})
	for range 3 { // this browser gets a new session, and its old stream ends as well
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Fatal("a stream goes on after its login ended")
		}
	}
}
