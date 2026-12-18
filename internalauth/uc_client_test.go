package internalauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kdays/chobits/kdaysuc"
)

func TestUCClientExchangeCodeBindsRedirectURI(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/oauth/token" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		var body struct {
			Code        string `json:"code"`
			RedirectURI string `json:"redirect_uri"`
			ExpireIn    int    `json:"expire_in"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body.Code != "code-1" || body.RedirectURI != "https://app.example.test/callback" || body.ExpireIn != 300 {
			t.Fatalf("body = %#v", body)
		}
		writeUCEnvelope(t, w, `{"access_token":"token-1"}`)
	}))
	defer server.Close()

	client := NewUCClient(kdaysuc.New(kdaysuc.Config{APIHost: server.URL, APIKey: "key", Secret: "secret"}))
	token, err := client.ExchangeCode(context.Background(), "code-1", "https://app.example.test/callback", 300)
	if err != nil {
		t.Fatalf("exchange code: %v", err)
	}
	if token != "token-1" {
		t.Fatalf("token = %q", token)
	}
}

func TestUCClientUserInfoUsesInternalProfileShape(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/oauth/me" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("X-TOKEN") != "token-1" {
			t.Fatalf("X-TOKEN = %q", r.Header.Get("X-TOKEN"))
		}
		writeUCEnvelope(t, w, `{
			"open_id":"open-1",
			"union_id":"union-1",
			"internal_subject":"subject-1",
			"display_name":"Ops User",
			"email":"ops@example.test",
			"avatar_url":"avatar-url",
			"expires_in":299,
			"verified_level":20,
			"auth_time":1699999900,
			"amr":["passkey"]
		}`)
	}))
	defer server.Close()

	client := NewUCClient(kdaysuc.New(kdaysuc.Config{APIHost: server.URL, APIKey: "key", Secret: "secret"}))
	info, err := client.UserInfo(context.Background(), "token-1")
	if err != nil {
		t.Fatalf("user info: %v", err)
	}
	if info.StableSubject() != "subject-1" || info.VerifiedLevel != 20 || info.AuthTime != 1699999900 || len(info.AMR) != 1 {
		t.Fatalf("unexpected user info: %+v", info)
	}
}

func writeUCEnvelope(t *testing.T, w http.ResponseWriter, data string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write([]byte(`{"code":0,"msg":"ok","data":` + data + `}`)); err != nil {
		t.Fatalf("write response: %v", err)
	}
}
