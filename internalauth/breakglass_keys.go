package internalauth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// GenerateBreakglassKeypair returns encoded public and private keys. The
// private key is intended for the offline UC CLI; applications only need the
// public half.
func GenerateBreakglassKeypair() (publicKey, privateKey string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return encodeBreakglassPublicKey(pub), encodeBreakglassPrivateKey(priv), nil
}

func ParseBreakglassPublicKey(encoded string) (ed25519.PublicKey, error) {
	raw, err := decodeBreakglassKey(encoded, BreakglassPublicKeyPrefix)
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: public key length", ErrBreakglassMalformed)
	}
	return ed25519.PublicKey(raw), nil
}

func ParseBreakglassPrivateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := decodeBreakglassKey(encoded, BreakglassPrivateKeyPrefix)
	if err != nil {
		return nil, err
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		derived := ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])
		if !bytes.Equal(derived[ed25519.SeedSize:], raw[ed25519.SeedSize:]) {
			return nil, fmt.Errorf("%w: private key public half mismatch", ErrBreakglassMalformed)
		}
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, fmt.Errorf("%w: private key length", ErrBreakglassMalformed)
	}
}

func BreakglassKeyID(publicKey ed25519.PublicKey) string {
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:8])
}

func encodeBreakglassPublicKey(publicKey ed25519.PublicKey) string {
	return BreakglassPublicKeyPrefix + base64.RawURLEncoding.EncodeToString(publicKey)
}

func encodeBreakglassPrivateKey(privateKey ed25519.PrivateKey) string {
	return BreakglassPrivateKeyPrefix + base64.RawURLEncoding.EncodeToString(privateKey)
}

func decodeBreakglassKey(encoded, prefix string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	value, ok := strings.CutPrefix(encoded, prefix)
	if !ok || value == "" {
		return nil, fmt.Errorf("%w: key prefix", ErrBreakglassMalformed)
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("%w: key encoding", ErrBreakglassMalformed)
	}
	return raw, nil
}
