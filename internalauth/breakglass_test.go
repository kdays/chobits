package internalauth

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBreakglassKeypairParseRoundTrip(t *testing.T) {
	t.Parallel()

	publicText, privateText, err := GenerateBreakglassKeypair()
	if err != nil {
		t.Fatalf("generate keypair: %v", err)
	}
	if !strings.HasPrefix(publicText, BreakglassPublicKeyPrefix) || !strings.HasPrefix(privateText, BreakglassPrivateKeyPrefix) {
		t.Fatalf("unexpected key prefixes: %q %q", publicText, privateText)
	}
	publicKey, err := ParseBreakglassPublicKey(publicText)
	if err != nil {
		t.Fatalf("parse public key: %v", err)
	}
	privateKey, err := ParseBreakglassPrivateKey(privateText)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	publicFromPrivate, ok := privateKey.Public().(ed25519.PublicKey)
	if !ok || !bytes.Equal(publicFromPrivate, publicKey) {
		t.Fatal("private key public half does not match public key")
	}
	if len(BreakglassKeyID(publicKey)) != 16 {
		t.Fatalf("key id = %q", BreakglassKeyID(publicKey))
	}
}

func TestBreakglassMintAndVerify(t *testing.T) {
	t.Parallel()

	_, privateText, verifier := newBreakglassFixture(t, time.Unix(1700000000, 0))
	issuer, err := NewBreakglassIssuer(BreakglassIssuerConfig{PrivateKey: privateText})
	if err != nil {
		t.Fatalf("issuer: %v", err)
	}
	issuer.now = func() time.Time { return time.Unix(1700000000, 0) }

	credential, err := issuer.Mint(BreakglassMintInput{
		Audience:    "bbs.admin",
		Environment: "prod",
		Subject:     "internal-subject-1",
		Email:       "ops@example.test",
		Reason:      "INC-123",
		Operator:    "ops",
		TTL:         10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if !strings.HasPrefix(credential.Token, BreakglassVersion+".") {
		t.Fatalf("token prefix = %q", credential.Token)
	}
	if credential.Claims.KeyID != issuer.KeyID() || credential.Claims.ID == "" {
		t.Fatalf("unexpected claims: %+v", credential.Claims)
	}

	claims, err := verifier.Verify(credential.Token)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if claims.Subject != "internal-subject-1" || claims.Email != "ops@example.test" || claims.Reason != "INC-123" || claims.Operator != "ops" {
		t.Fatalf("unexpected verified claims: %+v", claims)
	}
	if claims.IssuedAt != 1700000000 || claims.ExpiresAt != 1700000600 {
		t.Fatalf("claims time = %+v", claims)
	}
	if claims.KeyID != issuer.KeyID() {
		t.Fatalf("key id = %q, want %q", claims.KeyID, issuer.KeyID())
	}
}

func TestBreakglassVerifyRejectsMismatch(t *testing.T) {
	t.Parallel()

	publicText, privateText, _ := newBreakglassFixture(t, time.Unix(1700000000, 0))
	issuer, err := NewBreakglassIssuer(BreakglassIssuerConfig{PrivateKey: privateText})
	if err != nil {
		t.Fatalf("issuer: %v", err)
	}
	issuer.now = func() time.Time { return time.Unix(1700000000, 0) }
	credential, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "subject", Reason: "test", TTL: time.Minute})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	for _, tc := range []struct {
		name        string
		audience    string
		environment string
		issuer      string
		want        error
	}{
		{"audience", "media.admin", "prod", "", ErrBreakglassAudienceMismatch},
		{"environment", "bbs.admin", "staging", "", ErrBreakglassEnvironmentMismatch},
		{"issuer", "bbs.admin", "prod", "other-issuer", ErrBreakglassIssuerMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verifier, err := NewBreakglassVerifier(BreakglassVerifierConfig{
				Audience: tc.audience, Environment: tc.environment, Issuer: tc.issuer, PublicKeys: []string{publicText},
			})
			if err != nil {
				t.Fatalf("verifier: %v", err)
			}
			verifier.now = func() time.Time { return time.Unix(1700000000, 0) }
			if _, err := verifier.Verify(credential.Token); !errors.Is(err, tc.want) {
				t.Fatalf("verify error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestBreakglassVerifyRejectsTamperedUnknownExpiredAndLongLived(t *testing.T) {
	t.Parallel()

	_, privateText, verifier := newBreakglassFixture(t, time.Unix(1700000000, 0))
	issuer, err := NewBreakglassIssuer(BreakglassIssuerConfig{PrivateKey: privateText, MaxTTL: 2 * time.Hour})
	if err != nil {
		t.Fatalf("issuer: %v", err)
	}
	issuer.now = func() time.Time { return time.Unix(1700000000, 0) }
	credential, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "subject", Reason: "test", TTL: time.Minute})
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	tampered := tamperThirdTokenSegment(credential.Token)
	if _, err := verifier.Verify(tampered); !errors.Is(err, ErrBreakglassSignature) && !errors.Is(err, ErrBreakglassMalformed) {
		t.Fatalf("tampered error = %v", err)
	}

	otherPublic, _, err := GenerateBreakglassKeypair()
	if err != nil {
		t.Fatalf("other keypair: %v", err)
	}
	otherVerifier, err := NewBreakglassVerifier(BreakglassVerifierConfig{Audience: "bbs.admin", Environment: "prod", PublicKeys: []string{otherPublic}})
	if err != nil {
		t.Fatalf("other verifier: %v", err)
	}
	if _, err := otherVerifier.Verify(credential.Token); !errors.Is(err, ErrBreakglassUnknownKey) {
		t.Fatalf("unknown key error = %v", err)
	}

	verifier.now = func() time.Time { return time.Unix(1700000000+61+30, 0) }
	if _, err := verifier.Verify(credential.Token); !errors.Is(err, ErrBreakglassExpired) {
		t.Fatalf("expired error = %v", err)
	}

	verifier.now = func() time.Time { return time.Unix(1700000000, 0) }
	longLived, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "subject", Reason: "test", TTL: 90 * time.Minute})
	if err != nil {
		t.Fatalf("mint long lived: %v", err)
	}
	if _, err := verifier.Verify(longLived.Token); !errors.Is(err, ErrBreakglassTTL) {
		t.Fatalf("long ttl error = %v", err)
	}
}

func TestBreakglassMintValidation(t *testing.T) {
	t.Parallel()

	_, privateText, err := GenerateBreakglassKeypair()
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	issuer, err := NewBreakglassIssuer(BreakglassIssuerConfig{PrivateKey: privateText})
	if err != nil {
		t.Fatalf("issuer: %v", err)
	}
	if _, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", TTL: time.Minute}); !errors.Is(err, ErrBreakglassMissingIdentity) {
		t.Fatalf("missing identity error = %v", err)
	}
	if _, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "subject", TTL: time.Minute}); !errors.Is(err, ErrBreakglassMissingReason) {
		t.Fatalf("missing reason error = %v", err)
	}
	if _, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "subject", Reason: "test", TTL: 2 * time.Hour}); !errors.Is(err, ErrBreakglassTTL) {
		t.Fatalf("ttl error = %v", err)
	}
	if _, err := issuer.Mint(BreakglassMintInput{Audience: "bbs.admin", Environment: "prod", Subject: "sub\nject", Reason: "test", TTL: time.Minute}); err == nil {
		t.Fatal("control text accepted")
	}
}

func tamperThirdTokenSegment(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[2] == "" {
		return token + "x"
	}
	replacement := "A"
	if parts[2][0] == 'A' {
		replacement = "B"
	}
	parts[2] = replacement + parts[2][1:]
	return strings.Join(parts, ".")
}

func newBreakglassFixture(t *testing.T, now time.Time) (publicText, privateText string, verifier *BreakglassVerifier) {
	t.Helper()
	publicText, privateText, err := GenerateBreakglassKeypair()
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}
	verifier, err = NewBreakglassVerifier(BreakglassVerifierConfig{
		Audience: "bbs.admin", Environment: "prod", PublicKeys: []string{publicText},
	})
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	verifier.now = func() time.Time { return now }
	return publicText, privateText, verifier
}
