package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"nexora/backend/internal/service/authentication"
)

type authStub struct {
	loginResult                              *authentication.LoginResult
	loginErr                                 error
	sessionResult                            *authentication.SessionResult
	sessionErr                               error
	refreshResult                            *authentication.SessionResult
	refreshErr                               error
	logoutErr                                error
	loginInput                               authentication.LoginInput
	refreshCalls, validateCalls, logoutCalls int
}

func (s *authStub) Login(_ context.Context, in authentication.LoginInput) (*authentication.LoginResult, error) {
	s.loginInput = in
	return s.loginResult, s.loginErr
}
func (s *authStub) ValidateSession(_ context.Context, in authentication.SessionRequest) (*authentication.SessionResult, error) {
	s.validateCalls++
	if in.Token == "" {
		return nil, authentication.ErrAuthenticationFailed
	}
	return s.sessionResult, s.sessionErr
}
func (s *authStub) RefreshSession(_ context.Context, _ authentication.SessionRequest) (*authentication.SessionResult, error) {
	s.refreshCalls++
	return s.refreshResult, s.refreshErr
}
func (s *authStub) Logout(_ context.Context, _ authentication.SessionRequest) error {
	s.logoutCalls++
	return s.logoutErr
}

func authRouter(s *authStub, secure bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerAuthRoutes(r, s, nil, secure)
	return r
}

func TestAuthLoginCookieAndFailure(t *testing.T) {
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	s := &authStub{loginResult: &authentication.LoginResult{UserPublicID: "user-public", SessionToken: "opaque-secret", SessionExpiresAt: expires}}
	r := authRouter(s, true)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":" User@Example.com ","password":"correct"}`))
	req.RemoteAddr = "192.0.2.5:1234"
	r.ServeHTTP(res, req)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "opaque-secret") {
		t.Fatalf("login response code/body: %d %s", res.Code, res.Body.String())
	}
	if s.loginInput.Email != "user@example.com" {
		t.Fatalf("email was not canonicalized: %q", s.loginInput.Email)
	}
	cookie := res.Result().Cookies()[0]
	if cookie.Name != sessionCookieName || !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode || !cookie.Expires.Equal(expires) {
		t.Fatalf("unsafe cookie: %#v", cookie)
	}
	failed := &authStub{loginErr: authentication.ErrAuthenticationFailed}
	res = httptest.NewRecorder()
	authRouter(failed, true).ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"a@example.com","password":"wrong"}`)))
	if res.Code != http.StatusUnauthorized || !strings.Contains(res.Body.String(), "invalid credentials") || strings.Contains(res.Body.String(), "registered") {
		t.Fatalf("unsafe login error: %d %s", res.Code, res.Body.String())
	}
}

func TestAuthMiddlewareAndMe(t *testing.T) {
	valid := &authStub{sessionResult: &authentication.SessionResult{UserID: 9, UserPublicID: "public-user", MustChangePassword: true}}
	r := authRouter(valid, true)
	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/auth/me", nil))
	if res.Code != http.StatusUnauthorized || valid.validateCalls != 0 {
		t.Fatalf("missing cookie: %d calls=%d", res.Code, valid.validateCalls)
	}
	req := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "opaque"})
	res = httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "public-user") || !strings.Contains(res.Body.String(), "must_change_password") || strings.Contains(res.Body.String(), "token") {
		t.Fatalf("me response: %d %s", res.Code, res.Body.String())
	}
	invalid := &authStub{sessionErr: authentication.ErrAuthenticationFailed}
	req = httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "bad"})
	res = httptest.NewRecorder()
	authRouter(invalid, true).ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("invalid session status: %d", res.Code)
	}
}

func TestAuthRefreshAndLogout(t *testing.T) {
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	s := &authStub{refreshResult: &authentication.SessionResult{SessionToken: "rotated-secret", ExpiresAt: expires}}
	r := authRouter(s, false)
	req := httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "old"})
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Result().Cookies()[0].Value != "rotated-secret" || res.Result().Cookies()[0].Secure {
		t.Fatalf("refresh cookie: %d %#v", res.Code, res.Result().Cookies())
	}
	s.refreshErr = authentication.ErrAuthenticationFailed
	req = httptest.NewRequest(http.MethodPost, "/auth/refresh", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "expired"})
	res = httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized || res.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("failed refresh did not clear cookie: %d %#v", res.Code, res.Result().Cookies())
	}
	s.logoutErr = nil
	req = httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid"})
	res = httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent || s.logoutCalls != 1 || res.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout: %d calls=%d cookie=%#v", res.Code, s.logoutCalls, res.Result().Cookies())
	}
	_ = errors.New("coverage sentinel")
}

func TestAuthRejectsMalformedJSONAndHidesDependencyErrors(t *testing.T) {
	s := &authStub{loginErr: authentication.ErrDependencyFailure}
	r := authRouter(s, true)
	for _, body := range []string{`{`, `{"email":"a","password":"b","extra":1}`} {
		res := httptest.NewRecorder()
		r.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body)))
		if res.Code != http.StatusBadRequest {
			t.Fatalf("malformed body status=%d", res.Code)
		}
	}
	res := httptest.NewRecorder()
	r.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"a@example.com","password":"x"}`)))
	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), "dependency") {
		t.Fatalf("dependency error leaked: %d %s", res.Code, res.Body.String())
	}
}
