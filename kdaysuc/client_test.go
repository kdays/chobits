package kdaysuc

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUserInfoUnmarshalJSONSupportsNewFields(t *testing.T) {
	t.Parallel()

	payload := []byte(`{
		"avatar_url":"https://avatar.ikdays.com/1/189796_1672651442.jpg",
		"display_name":"amuse-bot",
		"email":"amuse@kdays.net",
		"expires_in":3599,
		"internal_subject":"subject-1",
		"open_id":"MDE5MDgyNng2",
		"push_key":"P82TDnk1BaZI0gNWElQ48d1kVxY",
		"union_id":"MTE5MTg0NC5rZGF5cw",
		"user_email":"amuse@kdays.net",
		"user_password":"hashed-password",
		"user_salt":"Tz7x4x",
		"verified_level":20,
		"auth_time":1699999900,
		"amr":["passkey"]
	}`)

	var info UserInfo
	if err := json.Unmarshal(payload, &info); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if info.UserNick != "amuse-bot" || info.Nick != "amuse-bot" {
		t.Fatalf("nick = %q/%q, want amuse-bot", info.UserNick, info.Nick)
	}
	if info.UserEmail != "amuse@kdays.net" || info.Email != "amuse@kdays.net" {
		t.Fatalf("email = %q/%q, want amuse@kdays.net", info.UserEmail, info.Email)
	}
	if info.PushKey != "P82TDnk1BaZI0gNWElQ48d1kVxY" {
		t.Fatalf("PushKey = %q", info.PushKey)
	}
	if info.UserSalt != "Tz7x4x" || info.Salt != "Tz7x4x" {
		t.Fatalf("salt = %q/%q, want Tz7x4x", info.UserSalt, info.Salt)
	}
	if info.ExpiresIn != 3599 {
		t.Fatalf("ExpiresIn = %d, want 3599", info.ExpiresIn)
	}
	if info.InternalSubject != "subject-1" || info.StableSubject() != "subject-1" || info.VerifiedLevel != 20 || info.AuthTime != 1699999900 || len(info.AMR) != 1 || info.AMR[0] != "passkey" {
		t.Fatalf("unexpected internal auth fields: %#v", info)
	}
}

func TestUserInfoUnmarshalJSONKeepsLegacyFields(t *testing.T) {
	t.Parallel()

	payload := []byte(`{
		"avatar_url":"https://avatar.ikdays.com/1/legacy.jpg",
		"open_id":"open-id",
		"union_id":"union-id",
		"user_email":"legacy@kdays.net",
		"user_nick":"legacy-user",
		"user_password":"legacy-password",
		"user_salt":"legacy-salt"
	}`)

	var info UserInfo
	if err := json.Unmarshal(payload, &info); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if info.UserNick != "legacy-user" || info.Nick != "legacy-user" {
		t.Fatalf("nick = %q/%q, want legacy-user", info.UserNick, info.Nick)
	}
	if info.UserEmail != "legacy@kdays.net" || info.Email != "legacy@kdays.net" {
		t.Fatalf("email = %q/%q, want legacy@kdays.net", info.UserEmail, info.Email)
	}
	if info.UserSalt != "legacy-salt" || info.Salt != "legacy-salt" {
		t.Fatalf("salt = %q/%q, want legacy-salt", info.UserSalt, info.Salt)
	}
}

func TestLoginURL(t *testing.T) {
	t.Parallel()

	got := LoginURL("https://uc.example.test/base/", "app-id", "/next")
	if !strings.HasPrefix(got, "https://uc.example.test/base/sso/login/?") {
		t.Fatalf("login url = %q", got)
	}
	if !strings.Contains(got, "client_id=app-id") || !strings.Contains(got, "state=%2Fnext") {
		t.Fatalf("login url missing query: %q", got)
	}
}

func TestClientSessionAccessTokenAndUserInfo(t *testing.T) {
	client := New(Config{
		APIHost: "https://uc.example.test",
		APIKey:  "app-key",
		Secret:  "secret",
		Timeout: time.Second,
	})
	client.now = func() time.Time { return time.Unix(1700000000, 0) }
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("X-API-KEY") != "app-key" {
			t.Fatalf("X-API-KEY = %q, want app-key", req.Header.Get("X-API-KEY"))
		}
		if req.Header.Get("X-SIGN-TIME") != "1700000000" {
			t.Fatalf("X-SIGN-TIME = %q, want fixed timestamp", req.Header.Get("X-SIGN-TIME"))
		}
		if req.Header.Get("X-SIGN") == "" {
			t.Fatalf("missing X-SIGN")
		}

		switch req.URL.Path {
		case "/api/v1/oauth/token":
			if req.Method != http.MethodPost {
				t.Fatalf("token method = %s, want POST", req.Method)
			}
			return jsonResponse(`{"code":0,"data":{"access_token":"session-token"}}`), nil
		case "/api/v1/oauth/me":
			if req.Method != http.MethodGet {
				t.Fatalf("user info method = %s, want GET", req.Method)
			}
			if req.Header.Get("Content-Type") != "" {
				t.Fatalf("GET Content-Type = %q, want empty", req.Header.Get("Content-Type"))
			}
			if req.Header.Get("X-TOKEN") != "session-token" {
				t.Fatalf("X-TOKEN = %q, want session-token", req.Header.Get("X-TOKEN"))
			}
			expectedSign := sha1.Sum([]byte("secret" + "1700000000"))
			if req.Header.Get("X-SIGN") != hex.EncodeToString(expectedSign[:]) {
				t.Fatalf("GET X-SIGN = %q, want empty-body signature", req.Header.Get("X-SIGN"))
			}
			return jsonResponse(`{"code":0,"data":{"avatar_url":"https://avatar.example.test/1.jpg","display_name":"Display User","email":"display@example.test","open_id":"openid-1","union_id":"unionid-1","user_password":"hashed-password","user_salt":"salt"}}`), nil
		default:
			t.Fatalf("unexpected path: %s", req.URL.Path)
			return nil, nil
		}
	})}

	sessionToken, err := client.SessionAccessToken(context.Background(), "access-code", 3600)
	if err != nil {
		t.Fatalf("session access token: %v", err)
	}
	if sessionToken != "session-token" {
		t.Fatalf("session token = %q, want session-token", sessionToken)
	}

	userInfo, err := client.UserInfo(context.Background(), sessionToken)
	if err != nil {
		t.Fatalf("user info: %v", err)
	}
	if userInfo.StableOpenID() != "unionid-1" || userInfo.Nick != "Display User" || userInfo.Avatar != "https://avatar.example.test/1.jpg" || userInfo.Password != "hashed-password" || userInfo.Salt != "salt" {
		t.Fatalf("unexpected user info: %#v", userInfo)
	}
}

func TestClientExchangeCodeBindsRedirectURI(t *testing.T) {
	client := New(Config{
		APIHost: "https://uc.example.test",
		APIKey:  "app-key",
		Secret:  "secret",
		Timeout: time.Second,
	})
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v1/oauth/token" {
			t.Fatalf("path = %s, want token", req.URL.Path)
		}
		var body struct {
			Code        string `json:"code"`
			RedirectURI string `json:"redirect_uri"`
			ExpireIn    int    `json:"expire_in"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.Code != "code-1" || body.RedirectURI != "https://app.example.test/internal-auth/callback" || body.ExpireIn != 300 {
			t.Fatalf("body = %#v", body)
		}
		return jsonResponse(`{"code":0,"data":{"access_token":"bound-token"}}`), nil
	})}

	token, err := client.ExchangeCode(context.Background(), "code-1", "https://app.example.test/internal-auth/callback", 300)
	if err != nil {
		t.Fatalf("exchange code: %v", err)
	}
	if token != "bound-token" {
		t.Fatalf("token = %q", token)
	}
	if _, err := client.ExchangeCode(context.Background(), "code-1", "", 300); err == nil {
		t.Fatal("empty redirect uri accepted")
	}
}

func TestClientCrossAuthorize(t *testing.T) {
	client := New(Config{
		APIHost: "https://uc.example.test",
		APIKey:  "target-key",
		Secret:  "secret",
		Timeout: time.Second,
	})
	client.now = func() time.Time { return time.Unix(1700000000, 0) }
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v1/oauth/cross-authorize" {
			t.Fatalf("path = %s, want cross-authorize", req.URL.Path)
		}
		if req.Header.Get("X-API-KEY") != "target-key" {
			t.Fatalf("X-API-KEY = %q, want target-key", req.Header.Get("X-API-KEY"))
		}
		var body struct {
			FromAPIKey string `json:"from_api_key"`
			FromToken  string `json:"from_token"`
			ExpireIn   int    `json:"expire_in"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.FromAPIKey != "source-key" || body.FromToken != "source-token" || body.ExpireIn != 7200 {
			t.Fatalf("body = %#v", body)
		}
		return jsonResponse(`{"code":0,"data":{"access_token":"target-token","token_type":"Bearer","expires_in":7200,"open_id":"op1","union_id":"un1"}}`), nil
	})}

	result, err := client.CrossAuthorize(context.Background(), "source-key", "source-token", 7200)
	if err != nil {
		t.Fatalf("cross authorize: %v", err)
	}
	if result.AccessToken != "target-token" || result.ExpiresIn != 7200 || result.UnionID != "un1" {
		t.Fatalf("result = %#v", result)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func jsonResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestCredentialErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		action  string
		code    int
		message string
		want    bool
	}{
		{"/oauth/me", -4, "未登录", true},
		{"/oauth/cross-authorize", -4, "来源Token无效或已过期", true},
		{"/oauth/cross-authorize", -4, "来源登录凭证已失效，请重新登录", true},
		{"/oauth/cross-authorize", -4, "应用签名错误", false},
		{"/oauth/cross-authorize", -4, "当前应用无权进行交叉授权", false},
		{"/oauth/me", -10, "storage error", false},
	} {
		err := callError(tc.action, 200, tc.code, tc.message)
		if got := IsCredentialExpired(err); got != tc.want {
			t.Fatalf("%+v got=%v", tc, got)
		}
	}
	if IsCredentialExpired(ErrUnavailable) {
		t.Fatal("network errors are not expired sessions")
	}
	if got := (UserInfo{OpenID: "open", UnionID: "  "}).StableOpenID(); got != "open" {
		t.Fatalf("identity=%q", got)
	}
}

func TestSignedIdentityKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		data map[string]any
		want string
	}{
		{"legacy", map[string]any{}, "open"},
		{"signed alias", map[string]any{"uc_identity": map[string]any{"open_id": "open", "union_id": "union"}}, "union,open"},
		{"mismatched identity", map[string]any{"uc_identity": map[string]any{"open_id": "other", "union_id": "victim"}}, "open"},
		{"unsigned alias", map[string]any{"union_id": "victim"}, "open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := strings.Join(SignedIdentityKeys("open", tc.data), ","); got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
