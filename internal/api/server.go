// Package api serves the web app and its JSON interface.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"keeptrack/internal/covers"
	"keeptrack/internal/detect"
	"keeptrack/internal/fetch"
	"keeptrack/internal/library"
	"keeptrack/internal/meta"
	"keeptrack/internal/trackers"
)

// Broker passes change notices to connected devices.
type Broker struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

// NewBroker returns an empty Broker.
func NewBroker() *Broker { return &Broker{subs: map[chan string]struct{}{}} }

// Publish announces that an item changed. A slow device gets an empty id, meaning "reload everything".
func (b *Broker) Publish(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		select {
		case c <- id:
		default:
			select {
			case <-c:
			default:
			}
			select {
			case c <- "":
			default:
			}
		}
	}
}

func (b *Broker) subscribe() (chan string, func()) {
	c := make(chan string, 32)
	b.mu.Lock()
	b.subs[c] = struct{}{}
	b.mu.Unlock()
	return c, func() {
		b.mu.Lock()
		delete(b.subs, c)
		b.mu.Unlock()
	}
}

// Server handles HTTP requests.
type Server struct {
	db        *pgxpool.Pool
	lib       *library.Library
	meta      *meta.Service
	covers    *covers.Store
	broker    *Broker
	web       fs.FS
	extension Downloads
	version   string
	logins    throttle
	setupCode string // what the first account asks for
	setups    throttle
}

// Downloads holds the browser extension in the two shapes that browsers want.
type Downloads struct {
	Unpack  []byte // a zip with one folder, for "Load unpacked"
	Install []byte // an xpi, for browsers that install the file itself
}

// New returns a Server. web holds the built web app.
func New(db *pgxpool.Pool, lib *library.Library, m *meta.Service, c *covers.Store, b *Broker, web fs.FS, extension Downloads, version string) *Server {
	return &Server{db: db, lib: lib, meta: m, covers: c, broker: b, web: web, extension: extension, version: version,
		logins: throttle{tries: map[string][]time.Time{}}, setupCode: newSetupCode(), setups: throttle{tries: map[string][]time.Time{}}}
}

type handler func(w http.ResponseWriter, r *http.Request) (any, error)

type access int

const (
	open    access = iota // anyone
	member                // a signed-in browser or the extension
	session               // a signed-in browser only
)

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	csrf := http.NewCrossOriginProtection()
	route := func(pattern string, need access, h handler) {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api/v1"+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			// Tokens are never sent by a browser on its own, so only cookie requests need the origin check.
			if bearer(r) == "" {
				if err := csrf.Check(r); err != nil {
					writeError(w, http.StatusForbidden, "This request came from another site.")
					return
				}
			}
			if need != open {
				ok, err := s.signedIn(r)
				if err != nil {
					s.fail(w, r, err)
					return
				}
				if !ok {
					writeError(w, http.StatusUnauthorized, "Sign in first.")
					return
				}
				if need == session && bearer(r) != "" {
					writeError(w, http.StatusForbidden, "Do this in the web app.")
					return
				}
			}
			out, err := h(w, r)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if out != nil {
				writeJSON(w, http.StatusOK, out)
			}
		})
	}
	s.routes(route)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, http.StatusNotFound, "Unknown address.") })
	mux.HandleFunc("GET /covers/{name}", s.cover)
	download := func(name, contentType string, data []byte) {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(data)
		})
	}
	download("keeptrack-extension.zip", "application/zip", s.extension.Unpack)
	// Sent as plain data, so that Firefox saves the file instead of refusing it as unsigned.
	download("keeptrack-extension.xpi", "application/octet-stream", s.extension.Install)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.db.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/", s.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) routes(route func(string, access, handler)) {
	type m = map[string]any
	done := m{"ok": true}

	route("GET /status", open, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		exists, err := s.hasOwner(r.Context())
		if err != nil {
			return nil, err
		}
		in, err := s.signedIn(r)
		return m{"setup_required": !exists, "signed_in": in, "version": s.version}, err
	})
	type credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	route("POST /setup", open, func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, err := body[struct {
			credentials
			Code string `json:"code"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		c.Username = strings.TrimSpace(c.Username)
		if c.Username == "" {
			return nil, library.InputError("Choose a user name.")
		}
		if len(c.Password) < minPassword {
			return nil, library.InputError(fmt.Sprintf("Use a password with at least %d characters.", minPassword))
		}
		exists, err := s.hasOwner(r.Context())
		if err != nil {
			return nil, err
		}
		if exists {
			return nil, errHasOwner
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !s.setups.allow(ip) {
			writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait five minutes and try again.")
			return nil, nil
		}
		if !sameSetupCode(c.Code, s.setupCode) {
			return nil, library.InputError("This setup code is wrong. Use the newest one in the server's log.")
		}
		tag, err := s.db.Exec(r.Context(), `INSERT INTO owner (username, password_hash) VALUES ($1,$2) ON CONFLICT DO NOTHING`, c.Username, HashPassword(c.Password))
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, errHasOwner
		}
		return done, s.startSession(w, r)
	})
	route("POST /login", open, func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, err := body[credentials](w, r)
		if err != nil {
			return nil, err
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !s.logins.allow(ip) {
			writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait five minutes and try again.")
			return nil, nil
		}
		var name, hash string
		err = s.db.QueryRow(r.Context(), `SELECT username, password_hash FROM owner`).Scan(&name, &hash)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if !checkPassword(hash, c.Password) || !strings.EqualFold(strings.TrimSpace(c.Username), name) {
			writeError(w, http.StatusUnauthorized, "That user name and password don't match.")
			return nil, nil
		}
		s.logins.reset(ip)
		return done, s.startSession(w, r)
	})
	route("POST /logout", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if _, err := s.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, tokenHash(c.Value)); err != nil {
				return nil, err
			}
		}
		http.SetCookie(w, s.cookie(r, "", -1))
		return done, nil
	})
	route("POST /password", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Current string `json:"current"`
			New     string `json:"new"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		var hash string
		if err := s.db.QueryRow(r.Context(), `SELECT password_hash FROM owner`).Scan(&hash); err != nil {
			return nil, err
		}
		if !checkPassword(hash, in.Current) {
			return nil, library.InputError("The current password is not right.")
		}
		if err := SetPassword(r.Context(), s.db, in.New); err != nil {
			return nil, err
		}
		return done, s.startSession(w, r)
	})

	// Library.
	route("GET /items", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.List(r.Context())
	})
	route("POST /items", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			library.Address
			Provider string `json:"provider"`
			ID       string `json:"id"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		if in.URL != "" {
			it, created, err := s.lib.AddURL(r.Context(), in.Address)
			return m{"item": it, "created": created}, err
		}
		it, err := s.lib.Add(r.Context(), in.Provider, in.ID, in.Status)
		return m{"item": it, "created": true}, err
	})
	route("GET /items/{id}", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		return s.lib.Detail(r.Context(), id)
	})
	route("PATCH /items/{id}", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		p, err := body[library.Patch](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.Update(r.Context(), id, p)
	})
	route("DELETE /items/{id}", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		return done, s.lib.Delete(r.Context(), id)
	})
	route("POST /items/{id}/advance", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		in, err := body[struct {
			Delta int `json:"delta"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.Advance(r.Context(), id, in.Delta)
	})
	route("POST /items/{id}/match", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		in, err := body[struct {
			Provider string `json:"provider"`
			ID       string `json:"id"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.Rematch(r.Context(), id, in.Provider, in.ID)
	})
	route("POST /items/{id}/refresh", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		return s.lib.Refresh(r.Context(), id)
	})
	route("POST /items/{id}/merge", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		in, err := body[struct {
			Into string `json:"into"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		if !reUUID.MatchString(in.Into) {
			return nil, library.ErrNotFound
		}
		return s.lib.Merge(r.Context(), id, in.Into)
	})
	route("POST /items/{id}/cover", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			in, err := body[struct {
				URL string `json:"url"`
			}](w, r)
			if err != nil {
				return nil, err
			}
			return s.lib.SetCoverURL(r.Context(), id, in.URL)
		}
		data, ext, err := fetch.ReadImage(r.Body)
		if err != nil {
			return nil, library.InputError("Could not use that image: " + err.Error() + ".")
		}
		return s.lib.SetCover(r.Context(), id, data, ext)
	})
	route("POST /items/{id}/links", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		in, err := body[struct {
			URL string `json:"url"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return done, s.lib.AddLink(r.Context(), id, in.URL)
	})
	route("DELETE /items/{id}/links/{link}", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		if !reUUID.MatchString(r.PathValue("link")) {
			return nil, library.ErrNotFound
		}
		return done, s.lib.DeleteLink(r.Context(), id, r.PathValue("link"))
	})
	route("GET /search", member, s.search)

	// Browser extension.
	route("POST /preview", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		p, err := body[detect.Page](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.Preview(r.Context(), p)
	})
	route("POST /capture", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		c, err := body[library.Capture](w, r)
		if err != nil {
			return nil, err
		}
		if c.ItemID != "" && !reUUID.MatchString(c.ItemID) {
			return nil, library.ErrNotFound
		}
		it, created, err := s.lib.Capture(r.Context(), c)
		if errors.Is(err, library.ErrNotTracked) {
			return m{"item": nil, "created": false}, nil
		}
		return m{"item": it, "created": created}, err
	})
	route("GET /sites", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.Sites(r.Context())
	})
	route("GET /site-rules", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.SiteRules(r.Context())
	})
	route("PUT /site-rules", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[library.SiteRule](w, r)
		if err != nil {
			return nil, err
		}
		if strings.Contains(in.Site, "/") { // the extension sends a full address, the server decides what the site is
			in.Site = detect.Site(in.Site)
		}
		return in, s.lib.SaveSiteRule(r.Context(), in)
	})
	route("DELETE /site-rules/{site}", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return done, s.lib.DeleteSiteRule(r.Context(), r.PathValue("site"))
	})

	// Imports and backups.
	route("POST /import/parse", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Text  string        `json:"text"`
			Pages []detect.Page `json:"pages"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		if len(in.Pages) > 0 {
			return s.lib.PreviewPages(r.Context(), in.Pages)
		}
		return s.lib.ParseLinks(r.Context(), in.Text)
	})
	route("POST /import/links", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Entries []library.Capture `json:"entries"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.ImportList(r.Context(), in.Entries)
	})
	route("POST /import/anilist", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Username string `json:"username"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.ImportAniList(r.Context(), in.Username)
	})
	route("POST /import/file", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.ImportFile(r.Context(), r.URL.Query().Get("name"), http.MaxBytesReader(w, r.Body, 32<<20))
	})
	route("GET /export/{service}", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		service := r.PathValue("service")
		if service != trackers.Letterboxd && service != trackers.Goodreads {
			return nil, library.ErrNotFound
		}
		planned := r.URL.Query().Get("list") == "planned"
		data, err := s.lib.ExportCSV(r.Context(), service, planned)
		if err != nil {
			return nil, err
		}
		name := service
		if planned {
			name += "-watchlist"
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="keeptrack-for-`+name+`.csv"`)
		_, err = w.Write(data)
		return nil, err
	})
	route("GET /export", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		b, err := s.lib.Export(r.Context())
		if err == nil {
			w.Header().Set("Content-Disposition", `attachment; filename="keeptrack-`+time.Now().Format(time.DateOnly)+`.json"`)
		}
		return b, err
	})
	route("POST /restore", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b library.Backup
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<20)).Decode(&b); err != nil {
			return nil, library.InputError("That file is not a KeepTrack backup.")
		}
		return s.lib.Restore(r.Context(), &b)
	})

	// Accounts and profiles on other services. Their tokens never leave the server.
	route("GET /connections", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.Connections(r.Context())
	})
	route("POST /connections/{service}", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[library.ConnectRequest](w, r)
		if err != nil {
			return nil, err
		}
		if err := s.lib.Connect(r.Context(), r.PathValue("service"), in); err != nil {
			return nil, err
		}
		return s.lib.Connections(r.Context())
	})
	route("POST /connections/{service}/finish", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Answer string `json:"answer"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return done, s.lib.FinishConnect(r.Context(), r.PathValue("service"), in.Answer)
	})
	route("POST /connections/{service}/sync", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return done, s.lib.SyncNow(r.Context(), r.PathValue("service"))
	})
	route("PATCH /connections/{service}", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Push bool `json:"push"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return done, s.lib.SetPush(r.Context(), r.PathValue("service"), in.Push)
	})
	route("DELETE /connections/{service}", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return done, s.lib.Disconnect(r.Context(), r.PathValue("service"))
	})

	// Files for the import pages of Letterboxd and Goodreads, which the extension fills in.
	route("GET /handoffs", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.Handoffs(r.Context())
	})
	route("GET /handoffs/{service}/{list}", member, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.HandoffFile(r.Context(), r.PathValue("service"), r.PathValue("list"))
	})
	route("POST /handoffs/{service}/{list}", member, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Entries map[string]string `json:"entries"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		return done, s.lib.HandedOver(r.Context(), r.PathValue("service"), r.PathValue("list"), in.Entries)
	})
	route("DELETE /handoffs/{service}/{list}", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return done, s.lib.OfferAgain(r.Context(), r.PathValue("service"), r.PathValue("list"))
	})

	// Look of the web app.
	route("GET /look", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.lib.Look(r.Context())
	})
	route("PUT /look", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[library.Look](w, r)
		if err != nil {
			return nil, err
		}
		return s.lib.SaveLook(r.Context(), in)
	})

	// Connected browsers.
	type token struct {
		ID         string     `json:"id" db:"id"`
		Name       string     `json:"name" db:"name"`
		CreatedAt  time.Time  `json:"created_at" db:"created_at"`
		LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	}
	route("GET /tokens", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		rows, err := s.db.Query(r.Context(), `SELECT id::text, name, created_at, last_used_at FROM api_tokens ORDER BY created_at DESC`)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByName[token])
	})
	route("POST /tokens", session, func(w http.ResponseWriter, r *http.Request) (any, error) {
		in, err := body[struct {
			Name string `json:"name"`
		}](w, r)
		if err != nil {
			return nil, err
		}
		if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
			in.Name = "Browser"
		}
		t, hash := newToken()
		_, err = s.db.Exec(r.Context(), `INSERT INTO api_tokens (name, token_hash) VALUES ($1,$2)`, in.Name, hash)
		return m{"token": t}, err
	})
	route("DELETE /tokens/{id}", session, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := itemID(r)
		if err != nil {
			return nil, err
		}
		tag, err := s.db.Exec(r.Context(), `DELETE FROM api_tokens WHERE id=$1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = library.ErrNotFound
		}
		return done, err
	})
	route("GET /events", member, s.events)
}

type searchHit struct {
	meta.Result
	KnownID string `json:"known_id"`
}

// search asks the providers for each kind at once and reports the ones that failed.
func (s *Server) search(_ http.ResponseWriter, r *http.Request) (any, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" || len(q) > 200 {
		return nil, library.InputError("Enter a title to search for.")
	}
	kinds := []string{detect.KindAnime, detect.KindTV, detect.KindMovie, detect.KindBook}
	if k := r.URL.Query().Get("kind"); k != "" {
		kinds = []string{k}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	results := make([][]meta.Result, len(kinds))
	errs := make([]error, len(kinds))
	var wg sync.WaitGroup
	for i, k := range kinds {
		wg.Go(func() { results[i], errs[i] = s.meta.Search(ctx, k, q) })
	}
	wg.Wait()
	known := map[string]string{}
	items, err := s.lib.List(r.Context())
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Provider != "" {
			known[it.Provider+"/"+it.ProviderID] = it.ID
		}
	}
	hits, failed := []searchHit{}, []string{}
	for i := range kinds {
		if errs[i] != nil {
			slog.Warn("search failed", "kind", kinds[i], "error", errs[i])
			failed = append(failed, kinds[i])
		}
		for _, res := range results[i] {
			hits = append(hits, searchHit{Result: res, KnownID: known[res.Provider+"/"+res.ID]})
		}
	}
	return map[string]any{"results": hits, "failed": failed}, nil
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) (any, error) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, stop := s.broker.subscribe()
	defer stop()
	fmt.Fprint(w, "retry: 3000\n\n")
	if err := rc.Flush(); err != nil {
		return nil, err
	}
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		var err error
		select {
		case <-r.Context().Done():
			return nil, nil
		case id := <-ch:
			_, err = fmt.Fprintf(w, "data: {\"id\":%q}\n\n", id)
		case <-beat.C:
			_, err = fmt.Fprint(w, ": still here\n\n")
		}
		if err != nil || rc.Flush() != nil {
			return nil, nil // the device went away
		}
	}
}

func (s *Server) cover(w http.ResponseWriter, r *http.Request) {
	ok, err := s.signedIn(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	path, valid := s.covers.Path(r.PathValue("name"))
	if !ok || !valid {
		http.NotFound(w, r)
		return
	}
	// Names come from the content, so a file never changes.
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if info, err := fs.Stat(s.web, name); name != "" && err == nil && !info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if strings.HasSuffix(name, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		http.ServeFileFS(w, r, s.web, name)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		http.NotFound(w, r)
		return
	}
	// Every other address is a page of the web app.
	page, err := fs.ReadFile(s.web, "index.html")
	if err != nil {
		http.Error(w, "The web app was not built into this program. Run \"make build\".", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

var reUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func itemID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if !reUUID.MatchString(id) {
		return "", library.ErrNotFound
	}
	return id, nil
}

func body[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&v); err != nil {
		return v, library.InputError("The request could not be read.")
	}
	return v, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("could not send response", "error", err)
	}
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var bad library.InputError
	switch {
	case r.Context().Err() != nil:
		return
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
	case errors.Is(err, library.ErrNotFound), errors.Is(err, meta.ErrNotFound):
		writeError(w, http.StatusNotFound, "That item no longer exists.")
	case strings.HasPrefix(r.URL.Path, "/api/v1/import/anilist"), strings.HasSuffix(r.URL.Path, "/match"):
		slog.Warn("metadata provider failed", "error", err)
		writeError(w, http.StatusBadGateway, "The metadata service did not answer. Try again in a minute.")
	case strings.HasPrefix(r.URL.Path, "/api/v1/connections/"):
		slog.Warn("a service failed", "error", err)
		writeError(w, http.StatusBadGateway, "The service did not answer as expected. Try again in a minute.")
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "Something went wrong on the server. The log has the details.")
	}
}
