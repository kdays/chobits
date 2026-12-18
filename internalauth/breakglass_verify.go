package internalauth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type BreakglassVerifierConfig struct {
	Audience    string
	Environment string
	Issuer      string
	PublicKeys  []string
	MaxTTL      time.Duration
	ClockSkew   time.Duration
}

type BreakglassVerifier struct {
	audience    string
	environment string
	issuer      string
	keys        map[string]ed25519.PublicKey
	maxTTL      time.Duration
	clockSkew   time.Duration
	now         func() time.Time
}

func NewBreakglassVerifier(config BreakglassVerifierConfig) (*BreakglassVerifier, error) {
	verifier := &BreakglassVerifier{
		audience:    strings.TrimSpace(config.Audience),
		environment: strings.TrimSpace(config.Environment),
		issuer:      strings.TrimSpace(config.Issuer),
		keys:        make(map[string]ed25519.PublicKey),
		maxTTL:      config.MaxTTL,
		clockSkew:   config.ClockSkew,
		now:         time.Now,
	}
	if verifier.audience == "" || verifier.environment == "" {
		return nil, fmt.Errorf("%w: audience and environment required", ErrBreakglassMalformed)
	}
	if verifier.issuer == "" {
		verifier.issuer = DefaultBreakglassIssuer
	}
	if verifier.maxTTL <= 0 {
		verifier.maxTTL = DefaultBreakglassMaxTTL
	}
	if verifier.clockSkew <= 0 {
		verifier.clockSkew = defaultBreakglassSkew
	}
	if len(config.PublicKeys) == 0 {
		return nil, fmt.Errorf("%w: at least one public key required", ErrBreakglassMalformed)
	}
	for _, encoded := range config.PublicKeys {
		publicKey, err := ParseBreakglassPublicKey(encoded)
		if err != nil {
			return nil, err
		}
		keyID := BreakglassKeyID(publicKey)
		if _, exists := verifier.keys[keyID]; exists {
			return nil, fmt.Errorf("%w: duplicate key id %s", ErrBreakglassMalformed, keyID)
		}
		verifier.keys[keyID] = publicKey
	}
	return verifier, nil
}

func (verifier *BreakglassVerifier) Verify(token string) (*BreakglassClaims, error) {
	if verifier == nil {
		return nil, fmt.Errorf("%w: nil verifier", ErrBreakglassMalformed)
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxBreakglassTokenLength {
		return nil, ErrBreakglassMalformed
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != BreakglassVersion {
		return nil, ErrBreakglassMalformed
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(payload) == 0 {
		return nil, ErrBreakglassMalformed
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != ed25519.SignatureSize {
		return nil, ErrBreakglassMalformed
	}

	var claims BreakglassClaims
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&claims); err != nil {
		return nil, ErrBreakglassMalformed
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, ErrBreakglassMalformed
	}

	publicKey, ok := verifier.keys[claims.KeyID]
	if !ok {
		return nil, ErrBreakglassUnknownKey
	}
	if !ed25519.Verify(publicKey, payload, signature) {
		return nil, ErrBreakglassSignature
	}

	if claims.Issuer != verifier.issuer {
		return nil, ErrBreakglassIssuerMismatch
	}
	if claims.Audience != verifier.audience {
		return nil, ErrBreakglassAudienceMismatch
	}
	if claims.Environment != verifier.environment {
		return nil, ErrBreakglassEnvironmentMismatch
	}
	if err := validateBreakglassClaimsShape(claims); err != nil {
		return nil, err
	}
	if claims.ExpiresAt <= claims.IssuedAt || claims.ExpiresAt-claims.IssuedAt > int64(durationSecondsCeil(verifier.maxTTL)) {
		return nil, ErrBreakglassTTL
	}

	now := verifier.now().Unix()
	skew := int64(durationSecondsCeil(verifier.clockSkew))
	if claims.NotBefore > now && claims.NotBefore-now > skew {
		return nil, ErrBreakglassNotYetValid
	}
	if now >= claims.ExpiresAt && now-claims.ExpiresAt >= skew {
		return nil, ErrBreakglassExpired
	}
	return &claims, nil
}

func validateBreakglassClaimsShape(claims BreakglassClaims) error {
	if claims.Issuer == "" || claims.Audience == "" || claims.Environment == "" || claims.KeyID == "" {
		return ErrBreakglassMalformed
	}
	if claims.IssuedAt <= 0 || claims.NotBefore <= 0 || claims.ExpiresAt <= 0 || claims.ID == "" {
		return ErrBreakglassMalformed
	}
	if claims.NotBefore > claims.ExpiresAt {
		return ErrBreakglassMalformed
	}
	if claims.Subject == "" && claims.Email == "" {
		return ErrBreakglassMissingIdentity
	}
	if claims.Reason == "" {
		return ErrBreakglassMissingReason
	}
	for _, item := range []struct {
		value string
		max   int
	}{
		{claims.Issuer, 128},
		{claims.Audience, 128},
		{claims.Environment, 64},
		{claims.Subject, 256},
		{claims.Email, 256},
		{claims.ID, 128},
		{claims.KeyID, 128},
		{claims.Reason, 256},
		{claims.Operator, 128},
	} {
		if len(item.value) > item.max || hasControlText(item.value) {
			return ErrBreakglassMalformed
		}
	}
	return nil
}

func hasControlText(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
