package security

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const DefaultRequestSignatureMaxAge = 5 * time.Minute

type SecretLookup func(r *http.Request, keyID string) ([]byte, error)

type RequestSignatureConfig struct {
	SecretLookup    SecretLookup
	Secret          []byte
	NonceCache      NonceCache
	MaxAge          time.Duration
	MaxBodyBytes    int64
	KeyHeader       string
	SignatureHeader string
	TimestampHeader string
	NonceHeader     string
}

func HMACSHA256Hex(secret, message []byte) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(message)
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyHMACSHA256Hex(secret, message []byte, signature string) bool {
	expected := HMACSHA256Hex(secret, message)
	return ConstantTimeEqual(expected, strings.ToLower(strings.TrimSpace(signature)))
}

func SignRequest(secret []byte, method, requestURI, timestamp, nonce string, body []byte) string {
	return HMACSHA256Hex(secret, CanonicalRequest(method, requestURI, timestamp, nonce, body))
}

func CanonicalRequest(method, requestURI, timestamp, nonce string, body []byte) []byte {
	bodyHash := sha256.Sum256(body)
	return []byte(strings.Join([]string{
		strings.ToUpper(strings.TrimSpace(method)),
		strings.TrimSpace(requestURI),
		strings.TrimSpace(timestamp),
		strings.TrimSpace(nonce),
		hex.EncodeToString(bodyHash[:]),
	}, "\n"))
}

func HMACRequestSignature(config RequestSignatureConfig) func(http.Handler) http.Handler {
	config = config.withDefaults()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := verifyRequestSignature(r, w, config); err != nil {
				status := http.StatusUnauthorized
				if err == errBodyTooLarge {
					status = http.StatusRequestEntityTooLarge
				}
				http.Error(w, err.Error(), status)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func verifyRequestSignature(r *http.Request, w http.ResponseWriter, config RequestSignatureConfig) error {
	signature := strings.TrimSpace(r.Header.Get(config.SignatureHeader))
	if signature == "" {
		return fmt.Errorf("missing %s", config.SignatureHeader)
	}
	timestamp := strings.TrimSpace(r.Header.Get(config.TimestampHeader))
	if timestamp == "" {
		return fmt.Errorf("missing %s", config.TimestampHeader)
	}
	nonce := strings.TrimSpace(r.Header.Get(config.NonceHeader))
	if nonce == "" {
		return fmt.Errorf("missing %s", config.NonceHeader)
	}
	if err := validateTimestamp(timestamp, config.MaxAge); err != nil {
		return err
	}

	secret, err := config.secretFor(r)
	if err != nil {
		return err
	}
	if len(secret) == 0 {
		return fmt.Errorf("request signing secret is empty")
	}

	body, err := readRequestBody(r, w, config.MaxBodyBytes)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	if !VerifyHMACSHA256Hex(secret, CanonicalRequest(r.Method, r.URL.RequestURI(), timestamp, nonce, body), signature) {
		return fmt.Errorf("invalid signature")
	}

	if config.NonceCache != nil {
		keyID := strings.TrimSpace(r.Header.Get(config.KeyHeader))
		ok, err := config.NonceCache.Use(r.Context(), keyID+":"+nonce, config.MaxAge)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("replayed nonce")
		}
	}
	return nil
}

func (config RequestSignatureConfig) withDefaults() RequestSignatureConfig {
	if config.MaxAge <= 0 {
		config.MaxAge = DefaultRequestSignatureMaxAge
	}
	if config.KeyHeader == "" {
		config.KeyHeader = "X-API-Key"
	}
	if config.SignatureHeader == "" {
		config.SignatureHeader = "X-Signature"
	}
	if config.TimestampHeader == "" {
		config.TimestampHeader = "X-Sign-Timestamp"
	}
	if config.NonceHeader == "" {
		config.NonceHeader = "X-Sign-Nonce"
	}
	return config
}

func (config RequestSignatureConfig) secretFor(r *http.Request) ([]byte, error) {
	if config.SecretLookup != nil {
		return config.SecretLookup(r, strings.TrimSpace(r.Header.Get(config.KeyHeader)))
	}
	return config.Secret, nil
}

var errBodyTooLarge = fmt.Errorf("request body too large")

func readRequestBody(r *http.Request, w http.ResponseWriter, maxBytes int64) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	reader := r.Body
	if maxBytes > 0 {
		reader = http.MaxBytesReader(w, r.Body, maxBytes)
	}
	body, err := io.ReadAll(reader)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) || strings.Contains(err.Error(), "http: request body too large") {
			return nil, errBodyTooLarge
		}
		return nil, err
	}
	return body, nil
}

func validateTimestamp(value string, maxAge time.Duration) error {
	unix, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp")
	}
	ts := time.Unix(unix, 0)
	if time.Since(ts) > maxAge || time.Until(ts) > maxAge {
		return fmt.Errorf("expired signature")
	}
	return nil
}
