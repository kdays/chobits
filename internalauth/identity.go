package internalauth

import "strings"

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

func IdentityFromUserInfo(info UCUserInfo) Identity {
	return Identity{
		Subject:         info.StableSubject(),
		OpenID:          strings.TrimSpace(info.OpenID),
		UnionID:         strings.TrimSpace(info.UnionID),
		DisplayName:     strings.TrimSpace(info.DisplayName),
		Email:           strings.TrimSpace(info.Email),
		AvatarURL:       strings.TrimSpace(info.AvatarURL),
		VerifiedLevel:   info.VerifiedLevel,
		AuthTime:        info.AuthTime,
		AuthMethods:     append([]string(nil), info.AMR...),
		AccessExpiresIn: info.ExpiresIn,
	}
}
