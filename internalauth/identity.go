package internalauth

import (
	"strings"

	"github.com/kdays/chobits/kdaysuc"
)

type Identity struct {
	Subject         string
	OpenID          string
	UnionID         string
	DisplayName     string
	Email           string
	AvatarURL       string
	VerifiedLevel   int
	AuthTime        int64
	AuthMethods     []string
	AccessExpiresIn int
}

type FlowResult struct {
	State    FlowState
	Identity Identity
}

func IdentityFromUserInfo(info kdaysuc.UserInfo) Identity {
	return Identity{
		Subject:         info.StableSubject(),
		OpenID:          strings.TrimSpace(info.OpenID),
		UnionID:         strings.TrimSpace(info.UnionID),
		DisplayName:     firstNonEmptyString(info.DisplayName, info.Nick, info.UserNick),
		Email:           firstNonEmptyString(info.Email, info.UserEmail),
		AvatarURL:       firstNonEmptyString(info.AvatarURL, info.Avatar),
		VerifiedLevel:   info.VerifiedLevel,
		AuthTime:        info.AuthTime,
		AuthMethods:     append([]string(nil), info.AMR...),
		AccessExpiresIn: info.ExpiresIn,
	}
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
