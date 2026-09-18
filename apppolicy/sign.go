package apppolicy

import (
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const DefaultSignSkew = 300 * time.Second

var (
	ErrMissingSign     = fmt.Errorf("missing request signature")
	ErrInvalidSignTime = fmt.Errorf("invalid sign time")
	ErrSignExpired     = fmt.Errorf("signature expired")
	ErrBadSign         = fmt.Errorf("invalid signature")
	ErrUnknownKey      = fmt.Errorf("unknown resource key")
	ErrPathDenied      = fmt.Errorf("path not allowed")
	ErrClientDisabled  = fmt.Errorf("client disabled")
)

// SignSHA1 returns sha1(rawBody + secret + signTime) hex, matching bbs-php / iOS.
func SignSHA1(secret, rawBody, signTime string) string {
	sum := sha1.Sum([]byte(rawBody + secret + signTime))
	return hex.EncodeToString(sum[:])
}

// VerifySign checks X-SIGN = sha1(rawBody + secret + X-SIGN-TIME) within skew.
func VerifySign(secret, rawBody, signTime, sign string, now time.Time, skew time.Duration) error {
	signTime = strings.TrimSpace(signTime)
	sign = strings.ToLower(strings.TrimSpace(sign))
	if signTime == "" || sign == "" {
		return ErrMissingSign
	}
	unix, err := strconv.ParseInt(signTime, 10, 64)
	if err != nil {
		return ErrInvalidSignTime
	}
	if skew <= 0 {
		skew = DefaultSignSkew
	}
	delta := now.Unix() - unix
	if delta < 0 {
		delta = -delta
	}
	if time.Duration(delta)*time.Second >= skew {
		return ErrSignExpired
	}
	expected := SignSHA1(secret, rawBody, signTime)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(sign)) != 1 {
		return ErrBadSign
	}
	return nil
}
