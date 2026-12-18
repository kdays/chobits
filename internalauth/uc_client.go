package internalauth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/kdays/chobits/kdaysuc"
)

// UCUserInfo is the internal-admin profile contract. It intentionally omits
// legacy password-sync fields; internal clients must not depend on the pwd
// capability.
type UCUserInfo struct {
	OpenID          string   `json:"open_id"`
	UnionID         string   `json:"union_id"`
	InternalSubject string   `json:"internal_subject"`
	DisplayName     string   `json:"display_name"`
	Email           string   `json:"email"`
	AvatarURL       string   `json:"avatar_url"`
	ExpiresIn       int      `json:"expires_in"`
	VerifiedLevel   int      `json:"verified_level"`
	AuthTime        int64    `json:"auth_time"`
	AMR             []string `json:"amr"`
}

func (info UCUserInfo) StableSubject() string {
	if subject := strings.TrimSpace(info.InternalSubject); subject != "" {
		return subject
	}
	if unionID := strings.TrimSpace(info.UnionID); unionID != "" {
		return unionID
	}
	return strings.TrimSpace(info.OpenID)
}

// UCClient adapts the generic signed kdaysuc transport to the narrower
// internal-admin contract. Keeping this type separate prevents internal auth
// claims from becoming part of the legacy kdaysuc.UserInfo API.
type UCClient struct {
	client *kdaysuc.Client
}

func NewUCClient(client *kdaysuc.Client) *UCClient {
	return &UCClient{client: client}
}

func (client *UCClient) ExchangeCode(ctx context.Context, accessCode, redirectURI string, expireIn int) (string, error) {
	if client == nil || client.client == nil {
		return "", fmt.Errorf("internal auth uc client unavailable")
	}
	accessCode = strings.TrimSpace(accessCode)
	redirectURI = strings.TrimSpace(redirectURI)
	if accessCode == "" || redirectURI == "" {
		return "", fmt.Errorf("internal auth exchange requires code and redirect uri")
	}
	if expireIn <= 0 {
		expireIn = durationSecondsCeil(defaultFlowAccessTokenTTL)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := client.client.Call(ctx, http.MethodPost, "/oauth/token", map[string]any{
		"code":         accessCode,
		"redirect_uri": redirectURI,
		"expire_in":    expireIn,
	}, "", &payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("kdays uc /oauth/token missing access_token")
	}
	return payload.AccessToken, nil
}

func (client *UCClient) UserInfo(ctx context.Context, accessToken string) (UCUserInfo, error) {
	if client == nil || client.client == nil {
		return UCUserInfo{}, fmt.Errorf("internal auth uc client unavailable")
	}
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return UCUserInfo{}, fmt.Errorf("internal auth user info requires access token")
	}
	var payload UCUserInfo
	if err := client.client.Call(ctx, http.MethodGet, "/oauth/me", nil, accessToken, &payload); err != nil {
		return UCUserInfo{}, err
	}
	return payload, nil
}
