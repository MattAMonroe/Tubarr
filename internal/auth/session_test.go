package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func createCookie(t *testing.T, s *Sessions, userID string) *http.Cookie {
	t.Helper()
	w := httptest.NewRecorder()
	if err := s.Create(w, userID); err != nil {
		t.Fatal(err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	return cookies[0]
}

func requestWithCookie(c *http.Cookie) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(c)
	return r
}

func TestSessionRoundTrip(t *testing.T) {
	s := NewSessions("secret", time.Hour)
	cookie := createCookie(t, s, "user-1")

	if cookie.HttpOnly != true {
		t.Error("cookie must be HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
	}

	id, ok := s.Read(requestWithCookie(cookie))
	if !ok || id != "user-1" {
		t.Errorf("Read = (%q, %v), want (user-1, true)", id, ok)
	}
}

func TestSessionNoCookie(t *testing.T) {
	s := NewSessions("secret", time.Hour)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, ok := s.Read(r); ok {
		t.Error("Read without cookie must fail")
	}
}

func TestSessionTamperedValue(t *testing.T) {
	s := NewSessions("secret", time.Hour)
	cookie := createCookie(t, s, "user-1")

	tampered := *cookie
	tampered.Value = tampered.Value[:len(tampered.Value)-2] + "xx"
	if _, ok := s.Read(requestWithCookie(&tampered)); ok {
		t.Error("tampered cookie must be rejected")
	}
}

func TestSessionWrongSecret(t *testing.T) {
	other := NewSessions("different-secret", time.Hour)
	cookie := createCookie(t, other, "user-1")

	s := NewSessions("secret", time.Hour)
	if _, ok := s.Read(requestWithCookie(cookie)); ok {
		t.Error("cookie signed with another secret must be rejected")
	}
}

func TestSessionExpired(t *testing.T) {
	// Negative TTL puts Expires in the past at creation time.
	s := NewSessions("secret", -time.Minute)
	cookie := createCookie(t, s, "user-1")

	if _, ok := s.Read(requestWithCookie(cookie)); ok {
		t.Error("expired session must be rejected")
	}
}

func TestSessionClear(t *testing.T) {
	s := NewSessions("secret", time.Hour)
	w := httptest.NewRecorder()
	s.Clear(w)

	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != sessionCookieName {
		t.Errorf("name = %q, want %q", c.Name, sessionCookieName)
	}
	if c.MaxAge >= 0 {
		t.Errorf("MaxAge = %d, want negative (expire now)", c.MaxAge)
	}
}
