package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"nexora/backend/internal/identity/email"
	"nexora/backend/internal/security/ratelimit"
	"nexora/backend/internal/service/authentication"

	"github.com/gin-gonic/gin"
)

const sessionCookieName = "nexora_session"
const sessionContextKey = "nexora.auth.session"

type authService interface {
	Login(context.Context, authentication.LoginInput) (*authentication.LoginResult, error)
	ValidateSession(context.Context, authentication.SessionRequest) (*authentication.SessionResult, error)
	RefreshSession(context.Context, authentication.SessionRequest) (*authentication.SessionResult, error)
	Logout(context.Context, authentication.SessionRequest) error
}

type loginLimiter interface {
	Allow(string, string, time.Time) error
}

type authHandler struct {
	service      authService
	limiter      loginLimiter
	secureCookie bool
}

func registerAuthRoutes(router *gin.Engine, service authService, limiter loginLimiter, secureCookie bool) {
	h := &authHandler{service: service, limiter: limiter, secureCookie: secureCookie}
	router.POST("/auth/login", h.login)
	router.POST("/auth/refresh", h.refresh)
	router.POST("/auth/logout", h.logout)
	router.GET("/auth/me", h.authenticate(), h.me)
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *authHandler) login(c *gin.Context) {
	var input loginRequest
	if err := decodeJSON(c, &input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	normalized, err := email.Canonicalize(input.Email)
	if err != nil || input.Password == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	if h.limiter != nil {
		ip := requestIP(c.Request)
		if ip == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}
		if err := h.limiter.Allow(normalized, ip.String(), time.Now().UTC()); err != nil {
			if errors.Is(err, ratelimit.ErrRateLimited) {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many login attempts"})
			} else {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "authentication unavailable"})
			}
			return
		}
	}
	result, err := h.service.Login(c.Request.Context(), authentication.LoginInput{Email: normalized, Password: input.Password})
	if err != nil {
		if errors.Is(err, authentication.ErrAuthenticationFailed) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "authentication unavailable"})
		}
		return
	}
	setSessionCookie(c, result.SessionToken, result.SessionExpiresAt, h.secureCookie)
	c.JSON(http.StatusOK, gin.H{"user_id": result.UserPublicID, "must_change_password": result.MustChangePassword, "expires_at": result.SessionExpiresAt})
}

func (h *authHandler) authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		cookie, err := c.Cookie(sessionCookieName)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		result, err := h.service.ValidateSession(c.Request.Context(), sessionRequest(c, cookie))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Set(sessionContextKey, result)
		c.Next()
	}
}

func (h *authHandler) me(c *gin.Context) {
	result, ok := c.Get(sessionContextKey)
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	session := result.(*authentication.SessionResult)
	c.JSON(http.StatusOK, gin.H{"user_id": session.UserPublicID, "must_change_password": session.MustChangePassword})
}

func (h *authHandler) refresh(c *gin.Context) {
	token, err := c.Cookie(sessionCookieName)
	if err != nil {
		clearSessionCookie(c, h.secureCookie)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	result, err := h.service.RefreshSession(c.Request.Context(), sessionRequest(c, token))
	if err != nil {
		clearSessionCookie(c, h.secureCookie)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	if result.SessionToken != "" {
		setSessionCookie(c, result.SessionToken, result.ExpiresAt, h.secureCookie)
	}
	c.JSON(http.StatusOK, gin.H{"expires_at": result.ExpiresAt})
}

func (h *authHandler) logout(c *gin.Context) {
	token, err := c.Cookie(sessionCookieName)
	if err == nil {
		if err := h.service.Logout(c.Request.Context(), sessionRequest(c, token)); err != nil && !errors.Is(err, authentication.ErrAuthenticationFailed) {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "authentication unavailable"})
			return
		}
	}
	clearSessionCookie(c, h.secureCookie)
	c.Status(http.StatusNoContent)
}

func sessionRequest(c *gin.Context, token string) authentication.SessionRequest {
	requestID := c.GetHeader("X-Request-ID")
	if len(requestID) > 128 || strings.ContainsAny(requestID, "\r\n\x00") {
		requestID = ""
	}
	return authentication.SessionRequest{Token: token, RequestID: requestID, SourceIP: requestIP(c.Request), UserAgent: truncate(c.Request.UserAgent(), 512)}
}

func requestIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil
	}
	return net.ParseIP(addr.String())
}

func decodeJSON(c *gin.Context, dst any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("invalid trailing request data")
	}
	return nil
}

func setSessionCookie(c *gin.Context, token string, expires time.Time, secure bool) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	c.SetCookie(sessionCookieName, token, maxAge, "/", "", secure, true)
	cookie := c.Writer.Header().Get("Set-Cookie")
	if cookie != "" {
		c.Writer.Header().Set("Set-Cookie", cookie+"; SameSite=Lax; Expires="+expires.UTC().Format(http.TimeFormat))
	}
}

func clearSessionCookie(c *gin.Context, secure bool) {
	c.SetCookie(sessionCookieName, "", -1, "/", "", secure, true)
	cookie := c.Writer.Header().Get("Set-Cookie")
	if cookie != "" {
		c.Writer.Header().Set("Set-Cookie", cookie+"; SameSite=Lax")
	}
}

func truncate(s string, limit int) string {
	if len(s) > limit {
		return s[:limit]
	}
	return s
}
