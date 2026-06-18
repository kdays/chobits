package security

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHMACRequestSignatureAllowsValidRequestAndRejectsReplay(t *testing.T) {
	secret := []byte("secret")
	body := []byte(`{"ok":true}`)
	timestamp := time.Now().Unix()
	nonce := "n1"
	signature := SignRequest(secret, http.MethodPost, "/hook?x=1", formatUnix(timestamp), nonce, body)

	handler := HMACRequestSignature(RequestSignatureConfig{
		Secret:     secret,
		NonceCache: NewMemoryNonceCache(),
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read restored body: %v", err)
		}
		if string(read) != string(body) {
			t.Fatalf("body = %q, want %q", read, body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	req := signedRequest(body, signature, timestamp, nonce)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}

	req = signedRequest(body, signature, timestamp, nonce)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("replay status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestCSRFMiddlewareRequiresTrustedOriginAndToken(t *testing.T) {
	handler := CSRFMiddleware(CSRFConfig{
		TrustedOrigins: []string{"https://app.example.com"},
		RequireToken:   true,
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodPost, "https://api.example.com/change", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("X-CSRF-Token", "token")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "token"})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}

	req = httptest.NewRequest(http.MethodPost, "https://api.example.com/change", nil)
	req.Host = "api.example.com"
	req.Header.Set("Origin", "https://evil.example.com")
	req.Header.Set("X-CSRF-Token", "token")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "token"})
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("untrusted status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestBodyLimitCapsRequestBody(t *testing.T) {
	handler := BodyLimit(3)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err == nil {
			t.Fatal("expected body limit error")
		}
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	}))

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("toolong"))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusRequestEntityTooLarge)
	}
}

func signedRequest(body []byte, signature string, timestamp int64, nonce string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/hook?x=1", strings.NewReader(string(body)))
	req.Header.Set("X-Signature", signature)
	req.Header.Set("X-Sign-Timestamp", formatUnix(timestamp))
	req.Header.Set("X-Sign-Nonce", nonce)
	return req
}

func formatUnix(value int64) string {
	return strconv.FormatInt(value, 10)
}
