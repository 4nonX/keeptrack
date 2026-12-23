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
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM owner)`).Scan(&exists)
	return exists, err
}

// SetupCode returns the code that creating the account needs, or nothing when
// the account exists. Every start of the server makes a new one.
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

// SetPassword replaces the owner's password and signs every device out.
func SetPassword(ctx context.Context, db *pgxpool.Pool, pw string) error {
	if len(pw) < minPassword {
		return library.InputError(fmt.Sprintf("Use a password with at least %d characters.", minPassword))
	}
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE owner SET password_hash=$1`, HashPassword(pw))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("there is no account yet, open KeepTrack in a browser to create it")
		}
		_, err = tx.Exec(ctx, `DELETE FROM sessions`)
		return err
	})
}

// throttle slows password guessing: ten tries per address in five minutes.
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

func (s *Server) startSession(w http.ResponseWriter, r *http.Request) error {
	token, hash := newToken()
	if _, err := s.db.Exec(r.Context(), `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `INSERT INTO sessions (token_hash, expires_at) VALUES ($1, $2)`, hash, time.Now().Add(sessionLife)); err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(r, token, int(sessionLife.Seconds())))
	return nil
}

func (s *Server) cookie(r *http.Request, value string, maxAge int) *http.Cookie {
	https := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	return &http.Cookie{Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: https, SameSite: http.SameSiteLaxMode}
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return t
}

// signedIn checks the session cookie or an extension token.
func (s *Server) signedIn(r *http.Request) (bool, error) {
	var ok bool
	if t := bearer(r); t != "" {
		err := s.db.QueryRow(r.Context(), `UPDATE api_tokens SET last_used_at=now() WHERE token_hash=$1 RETURNING true`, tokenHash(t)).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return ok, err
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false, nil
	}
	err = s.db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM sessions WHERE token_hash=$1 AND expires_at > now())`, tokenHash(c.Value)).Scan(&ok)
	return ok, err
}
