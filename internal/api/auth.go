package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"

	"keeptrack/internal/library"
)

const (
	sessionCookie = "keeptrack_session"
	sessionLife   = 90 * 24 * time.Hour
	minPassword   = 8
)

const (
	argonTime, argonMemory, argonThreads = 2, 19 * 1024, 1
)

// HashPassword returns an argon2id hash with its salt.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, 32)
	enc := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, enc(salt), enc(key))
}

func checkPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	return subtle.ConstantTimeCompare(argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want))), want) == 1
}

// Each check needs 19 MB, so only a few run at once and the others wait for their turn.
const (
	passwordChecks = 4
	passwordWait   = 10 * time.Second
)

var (
	checking = make(chan struct{}, passwordChecks)
	errBusy  = errors.New("too many passwords are being checked")
)

// verify is checkPassword for requests. It returns errBusy when no turn comes up in time.
func verify(ctx context.Context, hash, pw string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, passwordWait)
	defer cancel()
	select {
	case checking <- struct{}{}:
		defer func() { <-checking }()
		return checkPassword(hash, pw), nil
	case <-ctx.Done():
		return false, errBusy
	}
}

const errHasOwner = library.InputError("An account already exists. Sign in instead.")

// newSetupCode returns 60 random bits in a form that is easy to copy by hand.
func newSetupCode() string {
	t := rand.Text()
	return t[:4] + "-" + t[4:8] + "-" + t[8:12]
}

// sameSetupCode compares in constant time and forgives small letters, spaces and missing dashes.
func sameSetupCode(got, want string) bool {
	plain := strings.NewReplacer("-", "", " ", "")
	return subtle.ConstantTimeCompare(tokenHash(strings.ToUpper(plain.Replace(got))), tokenHash(plain.Replace(want))) == 1
}

func (s *Server) hasOwner(ctx context.Context) (exists bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM people)`).Scan(&exists)
	return exists, err
}

// SetupCode returns the code that creating the first account needs, or
// nothing when it exists. Every start of the server makes a new one.
func (s *Server) SetupCode(ctx context.Context) (string, error) {
	exists, err := s.hasOwner(ctx)
	if exists || err != nil {
		return "", err
	}
	return s.setupCode, nil
}

func newToken() (string, []byte) {
	t := rand.Text() + rand.Text()
	return t, tokenHash(t)
}

func tokenHash(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}

func checkNewPassword(pw string) error {
	if len(pw) < minPassword {
		return library.InputError(fmt.Sprintf("Use a password with at least %d characters.", minPassword))
	}
	return nil
}

// setPassword replaces a person's password, signs all their devices out and disconnects their extensions.
func setPassword(ctx context.Context, db *pgxpool.Pool, personID, pw string) error {
	if err := checkNewPassword(pw); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE people SET password_hash=$2 WHERE id=$1`, personID, HashPassword(pw)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE person_id=$1`, personID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM api_tokens WHERE person_id=$1`, personID)
		return err
	})
}

// ResetPassword replaces the password of the person with that user name. The
// name may be left out while there is only one person. It returns the name.
func ResetPassword(ctx context.Context, db *pgxpool.Pool, username, pw string) (string, error) {
	rows, err := db.Query(ctx, `SELECT id::text, username, is_owner FROM people WHERE $1='' OR lower(username)=lower($1) ORDER BY created_at`, strings.TrimSpace(username))
	if err != nil {
		return "", err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[person])
	if err != nil {
		return "", err
	}
	switch {
	case len(found) == 0 && username != "":
		return "", fmt.Errorf("nobody here has the user name %q", username)
	case len(found) == 0:
		return "", errors.New("there is no account yet, open KeepTrack in a browser to create it")
	case len(found) > 1:
		return "", errors.New("several people use this KeepTrack, so add the user name: reset-password NAME")
	}
	return found[0].Username, setPassword(ctx, db, found[0].ID, pw)
}

// person is somebody with a login and a library on this server.
type person struct {
	ID       string `db:"id"`
	Username string `db:"username"`
	// Owner may add and remove people.
	Owner bool `db:"is_owner"`
}

// throttle slows password guessing: ten tries per key in five minutes.
type throttle struct {
	mu    sync.Mutex
	tries map[string][]time.Time
}

func (t *throttle) allow(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	cut := time.Now().Add(-5 * time.Minute)
	for k, times := range t.tries {
		if times[len(times)-1].Before(cut) {
			delete(t.tries, k)
		}
	}
	recent := t.tries[key][:0:0]
	for _, at := range t.tries[key] {
		if at.After(cut) {
			recent = append(recent, at)
		}
	}
	if len(recent) >= 10 {
		return false
	}
	t.tries[key] = append(recent, time.Now())
	return true
}

func (t *throttle) reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.tries, key)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, personID string) error {
	token, hash := newToken()
	if _, err := s.db.Exec(r.Context(), `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `INSERT INTO sessions (token_hash, person_id, expires_at) VALUES ($1, $2, $3)`, hash, personID, time.Now().Add(sessionLife)); err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(r, token, int(sessionLife.Seconds())))
	return nil
}

func (s *Server) cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: overHTTPS(r), SameSite: http.SameSiteLaxMode}
}

func overHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// address is where the browser reached this server.
func address(r *http.Request) string {
	if overHTTPS(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return t
}

// loginKey is what login attempts are counted by. The user name is part of it, so
// that signing in with one's own password doesn't grant more guesses at another's.
func (s *Server) loginKey(r *http.Request, username string) string {
	return s.clientIP(r) + " " + string(tokenHash(strings.ToLower(strings.TrimSpace(username))))
}

// signedIn returns the person behind the session cookie or extension token, or nil.
func (s *Server) signedIn(r *http.Request) (*person, error) {
	sql := `SELECT p.id::text, p.username, p.is_owner FROM sessions s JOIN people p ON p.id=s.person_id WHERE s.token_hash=$1 AND s.expires_at > now()`
	var args []any
	if t := bearer(r); t != "" {
		// Servers before 2.0 only kept the hash of a code. Using it is what makes it known again.
		sql = `UPDATE api_tokens t SET last_used_at=now(), token=$2 FROM people p WHERE t.token_hash=$1 AND p.id=t.person_id RETURNING p.id::text, p.username, p.is_owner`
		args = []any{tokenHash(t), t}
	} else if c, err := r.Cookie(sessionCookie); err == nil {
		args = []any{tokenHash(c.Value)}
	} else {
		return nil, nil
	}
	p := &person{}
	err := s.db.QueryRow(r.Context(), sql, args...).Scan(&p.ID, &p.Username, &p.Owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// nobodysHash stands in for the password of a person that doesn't exist.
var nobodysHash = HashPassword(rand.Text())

type personKey struct{}

// personOf returns who sent a request. For routes that are open to anyone it is nobody.
func personOf(r *http.Request) person {
	p, _ := r.Context().Value(personKey{}).(person)
	return p
}

// libraryOf returns the library of the person who sent a request.
func (s *Server) libraryOf(r *http.Request) *library.Library { return s.lib.For(personOf(r).ID) }
