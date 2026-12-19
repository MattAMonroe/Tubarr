package auth

import (
	"crypto/sha256"
	"net/http"
	"time"

	"github.com/gorilla/securecookie"
)

const sessionCookieName = "tubarr_session"

type sessionValue struct {
	UserID  string
	Expires time.Time
}

// Sessions issues and reads HMAC-signed session cookies.
type Sessions struct {
	sc   *securecookie.SecureCookie
	ttl  time.Duration
	name string
}

// NewSessions builds a session manager. The secret is hashed down to the
// two 32-byte keys securecookie wants.
func NewSessions(secret string, ttl time.Duration) *Sessions {
	block := sha256.Sum256([]byte(secret))
	authKey := sha256.Sum256(append([]byte("tubarr-auth"), block[:]...))
	return &Sessions{
		sc:   securecookie.New(block[:], authKey[:]),
		ttl:  ttl,
		name: sessionCookieName,
	}
}

// Create sets a session cookie for userID.
func (s *Sessions) Create(w http.ResponseWriter, userID string) error {
	val := sessionValue{UserID: userID, Expires: time.Now().Add(s.ttl)}
	encoded, err := s.sc.Encode(s.name, val)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.name,
		Value:    encoded,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  val.Expires,
	})
	return nil
}

// Read returns the user ID for a valid, unexpired session cookie.
func (s *Sessions) Read(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(s.name)
	if err != nil {
		return "", false
	}
	var val sessionValue
	if err := s.sc.Decode(s.name, cookie.Value, &val); err != nil {
		return "", false
	}
	if time.Now().After(val.Expires) {
		return "", false
	}
	return val.UserID, true
}

// Clear expires the session cookie.
func (s *Sessions) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
