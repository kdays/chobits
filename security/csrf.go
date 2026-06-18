package security

import (
	"net/http"
	"net/url"
	"strings"
)

type CSRFConfig struct {
	TrustedOrigins []string
	TokenHeader    string
	CookieName     string
	RequireToken   bool
}

func CSRFMiddleware(config CSRFConfig) func(http.Handler) http.Handler {
	if config.TokenHeader == "" {
		config.TokenHeader = "X-CSRF-Token"
	}
	if config.CookieName == "" {
		config.CookieName = "csrf_token"
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !StateChangingMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			if !originAllowed(r, config.TrustedOrigins) {
				http.Error(w, "csrf origin check failed", http.StatusForbidden)
				return
			}
			if config.RequireToken && !doubleSubmitTokenValid(r, config.CookieName, config.TokenHeader) {
				http.Error(w, "csrf token check failed", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func doubleSubmitTokenValid(r *http.Request, cookieName, headerName string) bool {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	header := strings.TrimSpace(r.Header.Get(headerName))
	return header != "" && ConstantTimeEqual(cookie.Value, header)
}

func originAllowed(r *http.Request, trustedOrigins []string) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		return requestOriginMatches(r, origin, trustedOrigins)
	}
	referer := strings.TrimSpace(r.Header.Get("Referer"))
	if referer == "" {
		return false
	}
	refererOrigin, ok := originFromURL(referer)
	return ok && requestOriginMatches(r, refererOrigin, trustedOrigins)
}

func requestOriginMatches(r *http.Request, origin string, trustedOrigins []string) bool {
	normalized, ok := normalizeOrigin(origin)
	if !ok {
		return false
	}
	if normalized == requestOrigin(r) {
		return true
	}
	for _, trusted := range trustedOrigins {
		trusted, ok := normalizeOrigin(trusted)
		if ok && trusted == normalized {
			return true
		}
	}
	return false
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	}
	return scheme + "://" + strings.ToLower(r.Host)
}

func originFromURL(value string) (string, bool) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), true
}

func normalizeOrigin(value string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), true
}
