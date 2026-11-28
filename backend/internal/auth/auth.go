// Package auth implements the optional sign-in gate with signed session cookies.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/httpx"
)

// CookieName matches the cookie the frontend has always used.
const CookieName = "ocpp_sim_auth"

type Service struct {
	Enabled      bool
	username     string
	password     string
	secret       []byte
	ttl          time.Duration
	cookieSecure string
	limiter      *httpx.Limiter
	now          func() time.Time
}

// New builds the service. An empty secret yields a random per-process one
// (sessions then do not survive restarts); the second return reports that.
func New(enabled bool, username, password, secret string, ttl time.Duration, cookieSecure string) (*Service, bool) {
	generated := false
	key := []byte(secret)
	if len(key) == 0 {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
		generated = true
	}
	return &Service{
		Enabled: enabled, username: username, password: password,
		secret: key, ttl: ttl, cookieSecure: cookieSecure,
		limiter: httpx.NewLimiter(10, time.Minute), now: time.Now,
	}, generated
}

func (s *Service) sign(payload string) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Service) newToken() string {
	exp := strconv.FormatInt(s.now().Add(s.ttl).Unix(), 10)
	return exp + "." + s.sign(exp)
}

// Valid reports whether a cookie value is a correctly signed, unexpired token.
func (s *Service) Valid(token string) bool {
	exp, sig, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(exp))) {
		return false
	}
	ts, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && s.now().Unix() < ts
}

// Authenticated reports whether the request may use protected endpoints.
func (s *Service) Authenticated(r *http.Request) bool {
	if !s.Enabled {
		return true
	}
	c, err := r.Cookie(CookieName)
	return err == nil && s.Valid(c.Value)
}

func (s *Service) secureCookie(r *http.Request) bool {
	switch s.cookieSecure {
	case "true":
		return true
	case "false":
		return false
	}
	return httpx.IsHTTPS(r)
}

func (s *Service) setSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: s.newToken(), Path: "/",
		MaxAge: int(s.ttl.Seconds()), HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.secureCookie(r),
	})
}

func eq(a, b string) bool {
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// Login handles POST /api/auth.
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	if !s.Enabled {
		s.setSession(w, r)
		httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if !s.limiter.Allow(httpx.ClientIP(r)) {
		w.Header().Set("Retry-After", "60")
		httpx.JSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "Too many attempts, try again later"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)

	// Evaluate both comparisons unconditionally to keep timing uniform.
	userOK, passOK := eq(body.Username, s.username), eq(body.Password, s.password)
	if s.username != "" && s.password != "" && userOK && passOK {
		s.setSession(w, r)
		httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	httpx.JSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "Invalid credentials"})
}

// Logout handles DELETE /api/auth.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secureCookie(r),
	})
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Check handles GET /api/auth/check.
func (s *Service) Check(w http.ResponseWriter, r *http.Request) {
	if s.Authenticated(r) {
		httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	httpx.JSON(w, http.StatusUnauthorized, map[string]bool{"ok": false})
}
