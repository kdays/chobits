package apppolicy

import "time"

// CheckRequest verifies signature (unless SkipSign) then path ACL.
func CheckRequest(entry *Entry, method, path, rawBody, signTime, sign string, now time.Time, skew time.Duration) error {
	if entry == nil {
		return ErrUnknownKey
	}
	if !entry.SkipSign {
		if err := VerifySign(entry.Secret, rawBody, signTime, sign, now, skew); err != nil {
			return err
		}
	}
	if !MatchPath(entry.Mode, entry.Rules, method, path) {
		return ErrPathDenied
	}
	return nil
}
