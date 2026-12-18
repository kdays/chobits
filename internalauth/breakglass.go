package internalauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// BreakglassVersion is the fixed credential format version. The payload is
	// canonical JSON for BreakglassClaims and the signature is raw Ed25519.
	BreakglassVersion = "bg1"

	BreakglassPublicKeyPrefix  = "bgpub_"
	BreakglassPrivateKeyPrefix = "bgsec_"

	DefaultBreakglassIssuer  = "kdays-uc-breakglass"
	DefaultBreakglassTTL     = 10 * time.Minute
	DefaultBreakglassMaxTTL  = time.Hour
	defaultBreakglassSkew    = 30 * time.Second
	maxBreakglassTokenLength = 8192
)

var (
	ErrBreakglassMalformed           = errors.New("breakglass credential malformed")
	ErrBreakglassSignature           = errors.New("breakglass credential signature invalid")
	ErrBreakglassUnknownKey          = errors.New("breakglass credential key unknown")
	ErrBreakglassExpired             = errors.New("breakglass credential expired")
	ErrBreakglassNotYetValid         = errors.New("breakglass credential not yet valid")
	ErrBreakglassAudienceMismatch    = errors.New("breakglass credential audience mismatch")
	ErrBreakglassEnvironmentMismatch = errors.New("breakglass credential environment mismatch")
	ErrBreakglassIssuerMismatch      = errors.New("breakglass credential issuer mismatch")
	ErrBreakglassMissingIdentity     = errors.New("breakglass credential missing subject or email")
	ErrBreakglassMissingReason       = errors.New("breakglass credential missing reason")
	ErrBreakglassTTL                 = errors.New("breakglass credential ttl invalid")
)

// BreakglassClaims is the complete signed payload. It intentionally carries an
// identity assertion, never application permissions. Applications must resolve
// the identity and enforce their normal local authorization after verification.
type BreakglassClaims struct {
	Issuer      string `json:"iss"`
	Audience    string `json:"aud"`
	Environment string `json:"env"`
	Subject     string `json:"sub,omitempty"`
	Email       string `json:"email,omitempty"`
	IssuedAt    int64  `json:"iat"`
	NotBefore   int64  `json:"nbf"`
	ExpiresAt   int64  `json:"exp"`
	ID          string `json:"jti"`
	KeyID       string `json:"kid"`
	Reason      string `json:"reason,omitempty"`
	Operator    string `json:"operator,omitempty"`
}

type BreakglassCredential struct {
	Token  string
	Claims BreakglassClaims
}

type BreakglassIssuerConfig struct {
	PrivateKey string
	Issuer     string
	MaxTTL     time.Duration
}

type BreakglassIssuer struct {
	privateKey ed25519.PrivateKey
	keyID      string
	issuer     string
	maxTTL     time.Duration
	now        func() time.Time
}

type BreakglassMintInput struct {
	Audience    string
	Environment string
	Subject     string
	Email       string
	Reason      string
	Operator    string
	TTL         time.Duration
}

func NewBreakglassIssuer(config BreakglassIssuerConfig) (*BreakglassIssuer, error) {
	privateKey, err := ParseBreakglassPrivateKey(config.PrivateKey)
	if err != nil {
		return nil, err
	}
	issuer := strings.TrimSpace(config.Issuer)
	if issuer == "" {
		issuer = DefaultBreakglassIssuer
	}
	maxTTL := config.MaxTTL
	if maxTTL <= 0 {
		maxTTL = DefaultBreakglassMaxTTL
	}
	publicKey, ok := privateKey.Public().(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%w: private key public half", ErrBreakglassMalformed)
	}
	return &BreakglassIssuer{
		privateKey: privateKey,
		keyID:      BreakglassKeyID(publicKey),
		issuer:     issuer,
		maxTTL:     maxTTL,
		now:        time.Now,
	}, nil
}

func (issuer *BreakglassIssuer) KeyID() string {
	if issuer == nil {
		return ""
	}
	return issuer.keyID
}

func (issuer *BreakglassIssuer) Mint(input BreakglassMintInput) (*BreakglassCredential, error) {
	if issuer == nil {
		return nil, fmt.Errorf("%w: nil issuer", ErrBreakglassMalformed)
	}
	now := issuer.now().Unix()
	ttl := input.TTL
	if ttl == 0 {
		ttl = DefaultBreakglassTTL
	}
	if ttl <= 0 || ttl > issuer.maxTTL {
		return nil, fmt.Errorf("%w: must be positive and at most %s", ErrBreakglassTTL, issuer.maxTTL)
	}

	claims := BreakglassClaims{
		Issuer:      issuer.issuer,
		Audience:    strings.TrimSpace(input.Audience),
		Environment: strings.TrimSpace(input.Environment),
		Subject:     strings.TrimSpace(input.Subject),
		Email:       strings.TrimSpace(input.Email),
		IssuedAt:    now,
		NotBefore:   now,
		ExpiresAt:   now + int64(durationSecondsCeil(ttl)),
		KeyID:       issuer.keyID,
		Reason:      strings.TrimSpace(input.Reason),
		Operator:    strings.TrimSpace(input.Operator),
	}
	id, err := randomBreakglassID()
	if err != nil {
		return nil, err
	}
	claims.ID = id
	if err := validateBreakglassClaimsShape(claims); err != nil {
		return nil, err
	}

	payload, err := json.Marshal(claims)
	if err != nil {
		return nil, err
	}
	signature := ed25519.Sign(issuer.privateKey, payload)
	token := BreakglassVersion + "." + base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature)
	return &BreakglassCredential{Token: token, Claims: claims}, nil
}

func randomBreakglassID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
