package apppolicy

import (
	"bytes"
	"io"
	"net/http"
	"time"
)

const (
	HeaderAPIKey   = "X-API-KEY"
	HeaderSignTime = "X-SIGN-TIME"
	HeaderSign     = "X-SIGN"
)

type DeniedHandler func(w http.ResponseWriter, r *http.Request, err error)

// Middleware is a net/http middleware. Service code looks up the snapshot
// locally (cache); this does not call UC on the hot path.
func Middleware(lookup func(*http.Request) (*Entry, error), deny DeniedHandler) func(http.Handler) http.Handler {
	if deny == nil {
		deny = func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "apikey error", http.StatusUnauthorized)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			entry, err := lookup(r)
			if err != nil {
				deny(w, r, err)
				return
			}
			if entry == nil {
				deny(w, r, ErrUnknownKey)
				return
			}
			body, err := readBody(r)
			if err != nil {
				deny(w, r, err)
				return
			}
			if err := CheckRequest(entry, r.Method, r.URL.Path, string(body), r.Header.Get(HeaderSignTime), r.Header.Get(HeaderSign), time.Now(), DefaultSignSkew); err != nil {
				deny(w, r, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}
