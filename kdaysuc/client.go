package kdaysuc

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kdays/chobits/apppolicy"
)

var ErrUnavailable = errors.New("kdays uc service unavailable")

// EventResourcePolicyUpdated is pushed to a first-party service's
// notify_url after UC approves, rejects, or disables a resource grant.
const EventResourcePolicyUpdated = "resource.policy.updated"

type Authorizer interface {
	SessionAccessToken(ctx context.Context, accessCode string, expireIn int) (string, error)
	UserInfo(ctx context.Context, accessToken string) (UserInfo, error)
}

type Config struct {
	APIHost        string        `yaml:"api_host"`
	PublicHost     string        `yaml:"public_host"`
	APIKey         string        `yaml:"api_key"`
	Secret         string        `yaml:"secret"`
	AppID          string        `yaml:"app_id"`
	TimeoutSeconds int           `yaml:"timeout_seconds"`
	Timeout        time.Duration `yaml:"-"`
}

type UserInfo struct {
	OpenID          string   `json:"open_id"`
	UnionID         string   `json:"union_id"`
	InternalSubject string   `json:"internal_subject"`
	UserNick        string   `json:"user_nick"`
	Nick            string   `json:"nick,omitempty"`
	DisplayName     string   `json:"display_name,omitempty"`
	UserEmail       string   `json:"user_email"`
	Email           string   `json:"email,omitempty"`
	AvatarURL       string   `json:"avatar_url"`
	Avatar          string   `json:"avatar,omitempty"`
	UserSalt        string   `json:"user_salt"`
	Salt            string   `json:"salt,omitempty"`
	UserPasswd      string   `json:"user_password"`
	Password        string   `json:"password,omitempty"`
	ExpiresIn       int      `json:"expires_in,omitempty"`
	PushKey         string   `json:"push_key,omitempty"`
	VerifiedLevel   int      `json:"verified_level,omitempty"`
	AuthTime        int64    `json:"auth_time,omitempty"`
	AMR             []string `json:"amr,omitempty"`
}

func (info UserInfo) StableOpenID() string {
	if unionID := strings.TrimSpace(info.UnionID); unionID != "" {
		return unionID
	}
	return strings.TrimSpace(info.OpenID)
}

// StableSubject prefers the client-independent internal subject used by
// internal admin login, then falls back to the legacy union/open identifiers.
func (info UserInfo) StableSubject() string {
	if subject := strings.TrimSpace(info.InternalSubject); subject != "" {
		return subject
	}
	return info.StableOpenID()
}

type LoginResponse struct {
	AccessToken string `json:"access_token"`
}

type CrossAuthorizeResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	OpenID      string `json:"open_id"`
	UnionID     string `json:"union_id"`
}

type Client struct {
	cfg        Config
	httpClient *http.Client
	now        func() time.Time
}

func New(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: timeout},
		now:        time.Now,
	}
}

func NewClient(host, apiKey, secret string) *Client {
	return New(Config{
		APIHost: host,
		APIKey:  apiKey,
		Secret:  secret,
	})
}

func (client *Client) SessionAccessToken(ctx context.Context, accessCode string, expireIn int) (string, error) {
	if expireIn <= 0 {
		expireIn = 3600
	}
	var payload LoginResponse
	if err := client.Call(ctx, http.MethodPost, "/oauth/token", map[string]any{
		"code":      accessCode,
		"expire_in": expireIn,
	}, "", &payload); err != nil {
		return "", err
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("kdays uc /oauth/token missing access_token")
	}
	return payload.AccessToken, nil
}

// ExchangeCode exchanges an authorization code and binds the exchange to the
// exact redirect URI used when the code was issued. Internal admin login should
// use this instead of SessionAccessToken, which is kept for legacy callers.
func (client *Client) ExchangeCode(ctx context.Context, accessCode, redirectURI string, expireIn int) (string, error) {
	redirectURI = strings.TrimSpace(redirectURI)
	if redirectURI == "" {
		return "", fmt.Errorf("kdays uc /oauth/token redirect_uri required")
	}
	if expireIn <= 0 {
		expireIn = 3600
	}
	var payload LoginResponse
	if err := client.Call(ctx, http.MethodPost, "/oauth/token", map[string]any{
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

func (client *Client) AccessToken(ctx context.Context, accessCode string, expireIn int) (string, error) {
	return client.SessionAccessToken(ctx, accessCode, expireIn)
}

func (client *Client) GetAccessToken(accessCode string, expireIn ...int) (string, error) {
	exp := 3600
	if len(expireIn) > 0 {
		exp = expireIn[0]
	}
	return client.SessionAccessToken(context.Background(), accessCode, exp)
}

func (client *Client) CrossAuthorize(ctx context.Context, fromAPIKey, fromToken string, expireIn int) (*CrossAuthorizeResponse, error) {
	if expireIn <= 0 {
		expireIn = 3600
	}
	var payload CrossAuthorizeResponse
	if err := client.Call(ctx, http.MethodPost, "/oauth/cross-authorize", map[string]any{
		"from_api_key": fromAPIKey,
		"from_token":   fromToken,
		"expire_in":    expireIn,
	}, "", &payload); err != nil {
		return nil, err
	}
	if payload.AccessToken == "" {
		return nil, fmt.Errorf("kdays uc /oauth/cross-authorize missing access_token")
	}
	return &payload, nil
}

func (client *Client) GetCrossAuthorizedToken(fromAPIKey, fromToken string, expireIn ...int) (string, error) {
	exp := 3600
	if len(expireIn) > 0 {
		exp = expireIn[0]
	}
	result, err := client.CrossAuthorize(context.Background(), fromAPIKey, fromToken, exp)
	if err != nil {
		return "", err
	}
	return result.AccessToken, nil
}

func (client *Client) DisableResourceGrant(ctx context.Context, grantID uint64) error {
	if grantID == 0 {
		return fmt.Errorf("missing grant id")
	}
	return client.Call(ctx, http.MethodPost, fmt.Sprintf("/resource-policy/grants/%d/disable", grantID), map[string]any{}, "", nil)
}

func (client *Client) ResourcePolicySnapshot(ctx context.Context, service string) (*apppolicy.Snapshot, error) {
	service = strings.TrimSpace(service)
	if service == "" {
		return nil, fmt.Errorf("missing resource service")
	}
	var snap apppolicy.Snapshot
	if err := client.Call(ctx, http.MethodGet, "/resource-policy/snapshot?service="+url.QueryEscape(service), nil, "", &snap); err != nil {
		return nil, err
	}
	snap.Index()
	return &snap, nil
}

func (client *Client) UserInfo(ctx context.Context, accessToken string) (UserInfo, error) {
	var payload UserInfo
	if err := client.Call(ctx, http.MethodGet, "/oauth/me", nil, accessToken, &payload); err != nil {
		return UserInfo{}, err
	}
	return payload, nil
}

func (client *Client) GetUserInfo(accessToken string) (*UserInfo, error) {
	info, err := client.UserInfo(context.Background(), accessToken)
	if err != nil {
		return nil, err
	}
	return &info, nil
}

func (client *Client) LoginURL(state string) string {
	return LoginURL(client.cfg.PublicHost, client.cfg.AppID, state)
}

func LoginURL(host string, clientID string, state string) string {
	parsed, err := url.Parse(strings.TrimRight(host, "/"))
	if err != nil {
		return ""
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/sso/login/"
	query := parsed.Query()
	if clientID != "" {
		query.Set("client_id", clientID)
	}
	if state != "" {
		query.Set("state", state)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func (client *Client) Call(ctx context.Context, method string, action string, payload any, accessToken string, target any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil || client.cfg.APIHost == "" || client.cfg.APIKey == "" || client.cfg.Secret == "" {
		return ErrUnavailable
	}

	bodyText := ""
	if payload != nil {
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyText = string(body)
	}

	signTime := fmt.Sprintf("%d", client.now().Unix())
	signHash := sha1.Sum([]byte(bodyText + client.cfg.Secret + signTime))

	var bodyReader io.Reader
	if method != http.MethodGet {
		bodyReader = bytes.NewReader([]byte(bodyText))
	}
	request, err := http.NewRequestWithContext(ctx, method, client.endpoint(action), bodyReader)
	if err != nil {
		return err
	}
	if method != http.MethodGet {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("X-API-KEY", client.cfg.APIKey)
	request.Header.Set("X-SIGN-TIME", signTime)
	request.Header.Set("X-SIGN", hex.EncodeToString(signHash[:]))
	if accessToken != "" {
		request.Header.Set("X-TOKEN", accessToken)
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("kdays uc network error: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil {
		return fmt.Errorf("kdays uc %s read response: %w", action, err)
	}
	var envelope struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if len(responseBody) > 0 {
		if err := json.Unmarshal(responseBody, &envelope); err != nil {
			return fmt.Errorf("kdays uc %s invalid json response: http_status=%d: %w", action, response.StatusCode, err)
		}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return callError(action, response.StatusCode, envelope.Code, envelope.Msg)
	}
	if envelope.Code != 0 {
		return callError(action, response.StatusCode, envelope.Code, envelope.Msg)
	}
	if target != nil {
		if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
			return fmt.Errorf("kdays uc %s missing data", action)
		}
		if err := json.Unmarshal(envelope.Data, target); err != nil {
			return err
		}
	}
	return nil
}

func callError(action string, statusCode int, code int, message string) error {
	if message == "" {
		message = "kdays_uc_error"
	}
	return &RemoteError{Action: action, HTTPStatus: statusCode, Code: code, Message: message}
}

func (client *Client) endpoint(action string) string {
	host := strings.TrimRight(client.cfg.APIHost, "/")
	return host + "/api/v1" + action
}

func (info *UserInfo) UnmarshalJSON(data []byte) error {
	type alias struct {
		OpenID          string   `json:"open_id"`
		UnionID         string   `json:"union_id"`
		InternalSubject string   `json:"internal_subject"`
		UserNick        string   `json:"user_nick"`
		DisplayName     string   `json:"display_name"`
		UserEmail       string   `json:"user_email"`
		Email           string   `json:"email"`
		AvatarURL       string   `json:"avatar_url"`
		UserAvatar      string   `json:"user_avatar"`
		UserPassword    string   `json:"user_password"`
		UserPwd         string   `json:"user_pwd"`
		UserSalt        string   `json:"user_salt"`
		ExpiresIn       int      `json:"expires_in"`
		PushKey         string   `json:"push_key"`
		VerifiedLevel   int      `json:"verified_level"`
		AuthTime        int64    `json:"auth_time"`
		AMR             []string `json:"amr"`
	}

	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	info.OpenID = raw.OpenID
	info.UnionID = raw.UnionID
	info.InternalSubject = raw.InternalSubject
	info.UserNick = firstNonEmpty(raw.UserNick, raw.DisplayName)
	info.Nick = info.UserNick
	info.DisplayName = firstNonEmpty(raw.DisplayName, raw.UserNick)
	info.UserEmail = firstNonEmpty(raw.UserEmail, raw.Email)
	info.Email = info.UserEmail
	info.AvatarURL = firstNonEmpty(raw.AvatarURL, raw.UserAvatar)
	info.Avatar = info.AvatarURL
	info.UserPasswd = firstNonEmpty(raw.UserPassword, raw.UserPwd)
	info.Password = info.UserPasswd
	info.UserSalt = raw.UserSalt
	info.Salt = raw.UserSalt
	info.ExpiresIn = raw.ExpiresIn
	info.PushKey = raw.PushKey
	info.VerifiedLevel = raw.VerifiedLevel
	info.AuthTime = raw.AuthTime
	info.AMR = append([]string(nil), raw.AMR...)

	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// RemoteError preserves UC business codes without requiring callers to parse Error().
type RemoteError struct {
	Action     string
	HTTPStatus int
	Code       int
	Message    string
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("kdays uc %s failed: http_status=%d code=%d msg=%s", e.Action, e.HTTPStatus, e.Code, e.Message)
}

// Cross-authorize historically uses -4 for configuration errors too. Only the
// source-credential failure permits clients to retry after renewing their UC token.
func IsCredentialExpired(err error) bool {
	var remote *RemoteError
	if !errors.As(err, &remote) || remote.Code != -4 {
		return false
	}
	switch remote.Action {
	case "/oauth/me":
		return true
	case "/oauth/cross-authorize":
		return remote.Message == "来源Token无效或已过期" || remote.Message == "来源登录凭证已失效，请重新登录"
	default:
		return false
	}
}

// SignedIdentityKeys is called only after verifying the existing UC webhook
// signature over [event, open_id, data, push_at]. Never use top-level union_id.
func SignedIdentityKeys(openID string, data map[string]any) []string {
	keys := []string{}
	if identity, ok := data["uc_identity"].(map[string]any); ok && identity["open_id"] == openID {
		if unionID, ok := identity["union_id"].(string); ok && strings.TrimSpace(unionID) != "" {
			keys = append(keys, strings.TrimSpace(unionID))
		}
	}
	if openID = strings.TrimSpace(openID); openID != "" {
		keys = append(keys, openID)
	}
	return keys
}
