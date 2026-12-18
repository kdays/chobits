package internalauth

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

const (
	flowStateVersion = "ias1"

	defaultFlowStateTTL       = 10 * time.Minute
	defaultFlowAccessTokenTTL = 5 * time.Minute
	maxFlowStateTokenLength   = 4096
)

var (
	ErrFlowConfigInvalid      = errors.New("internal auth flow config invalid")
	ErrFlowStateMalformed     = errors.New("internal auth state malformed")
	ErrFlowStateSignature     = errors.New("internal auth state signature invalid")
	ErrFlowStateExpired       = errors.New("internal auth state expired")
	ErrFlowStateNonceMismatch = errors.New("internal auth state nonce mismatch")
	ErrFlowReturnToInvalid    = errors.New("internal auth return_to invalid")
	ErrFlowIdentityMissing    = errors.New("internal auth identity missing stable subject")
)

type FlowState struct {
	Nonce       string `json:"nonce"`
	ClientID    string `json:"client_id"`
	RedirectURI string `json:"redirect_uri"`
	ReturnTo    string `json:"return_to,omitempty"`
	IssuedAt    int64  `json:"iat"`
	ExpiresAt   int64  `json:"exp"`
}

func (flow *Flow) VerifyState(stateToken string) (*FlowState, error) {
	if flow == nil {
		return nil, fmt.Errorf("%w: nil flow", ErrFlowConfigInvalid)
	}
	stateToken = strings.TrimSpace(stateToken)
	if stateToken == "" || len(stateToken) > maxFlowStateTokenLength {
		return nil, ErrFlowStateMalformed
	}
	parts := strings.Split(stateToken, ".")
	if len(parts) != 3 || parts[0] != flowStateVersion {
		return nil, ErrFlowStateMalformed
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(payload) == 0 {
		return nil, ErrFlowStateMalformed
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrFlowStateMalformed
	}
	mac := hmac.New(sha256.New, flow.stateSecret)
	_, _ = mac.Write(payload)
	if subtle.ConstantTimeCompare(signature, mac.Sum(nil)) != 1 {
		return nil, ErrFlowStateSignature
	}

	var state FlowState
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return nil, ErrFlowStateMalformed
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, ErrFlowStateMalformed
	}
	if state.Nonce == "" || state.ClientID != flow.clientID || state.RedirectURI != flow.redirectURI || state.IssuedAt <= 0 || state.ExpiresAt <= state.IssuedAt {
		return nil, ErrFlowStateMalformed
	}
	if state.ReturnTo != "" {
		if err := ValidateReturnTo(state.ReturnTo); err != nil {
			return nil, err
		}
	}
	if flow.now().Unix() >= state.ExpiresAt {
		return nil, ErrFlowStateExpired
	}
	return &state, nil
}

// ValidateReturnTo accepts only local absolute paths. It intentionally rejects
// absolute URLs, protocol-relative URLs and control characters so applications
// can use the value in a post-login redirect without reimplementing the check.
func ValidateReturnTo(value string) error {
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.Contains(value, "\\") {
		return ErrFlowReturnToInvalid
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return ErrFlowReturnToInvalid
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return ErrFlowReturnToInvalid
	}
	return nil
}

func (flow *Flow) encodeState(state FlowState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, flow.stateSecret)
	_, _ = mac.Write(payload)
	return flowStateVersion + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
