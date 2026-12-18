package internalauth

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

func TestFlowStartAndFinish(t *testing.T) {
	t.Parallel()

	flow := newTestFlow(t, time.Unix(1700000000, 0))
	start, err := flow.Start("/admin?tab=users")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	loginURL, err := url.Parse(start.URL)
	if err != nil {
		t.Fatalf("parse login url: %v", err)
	}
	if loginURL.Scheme != "https" || loginURL.Host != "uc.example.test" || loginURL.Path != "/sso/login/" {
		t.Fatalf("unexpected login url: %q", start.URL)
	}
	query := loginURL.Query()
	if query.Get("client_id") != "kd.ops" || query.Get("redirect_uri") != "https://bbs.example.test/internal-auth/callback" || query.Get("state") != start.State {
		t.Fatalf("unexpected login query: %s", query.Encode())
	}
	if start.Nonce == "" || start.ExpiresAt != 1700000600 {
		t.Fatalf("unexpected start: %+v", start)
	}

	exchanger := &fakeCodeExchanger{
		accessToken: "atk-1",
		userInfo: UCUserInfo{
			OpenID:          "open-1",
			UnionID:         "union-1",
			InternalSubject: "subject-1",
			DisplayName:     "Ops User",
			Email:           "ops@example.test",
			AvatarURL:       "https://avatar.example.test/1.png",
			VerifiedLevel:   20,
			AuthTime:        1699999900,
			AMR:             []string{"passkey"},
			ExpiresIn:       299,
		},
	}
	result, err := flow.Finish(context.Background(), exchanger, "code-1", start.State, start.Nonce)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if exchanger.code != "code-1" || exchanger.redirectURI != flow.redirectURI || exchanger.expireIn != 300 {
		t.Fatalf("exchange call = %#v", exchanger)
	}
	if exchanger.userInfoToken != "atk-1" {
		t.Fatalf("user info token = %q", exchanger.userInfoToken)
	}
	if result.State.ReturnTo != "/admin?tab=users" {
		t.Fatalf("return_to = %q", result.State.ReturnTo)
	}
	identity := result.Identity
	if identity.Subject != "subject-1" || identity.OpenID != "open-1" || identity.UnionID != "union-1" || identity.DisplayName != "Ops User" || identity.Email != "ops@example.test" || identity.VerifiedLevel != 20 || identity.AuthTime != 1699999900 || len(identity.AuthMethods) != 1 || identity.AccessExpiresIn != 299 {
		t.Fatalf("unexpected identity: %+v", identity)
	}
}

func TestFlowRejectsNonceMismatchAndBadState(t *testing.T) {
	t.Parallel()

	flow := newTestFlow(t, time.Unix(1700000000, 0))
	start, err := flow.Start("/")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	exchanger := &fakeCodeExchanger{accessToken: "atk", userInfo: UCUserInfo{OpenID: "open"}}
	if _, err := flow.Finish(context.Background(), exchanger, "code", start.State, "wrong-nonce"); !errors.Is(err, ErrFlowStateNonceMismatch) {
		t.Fatalf("nonce error = %v", err)
	}
	if exchanger.exchangeCalls != 0 {
		t.Fatal("exchange happened before nonce validation passed")
	}

	tampered := tamperThirdTokenSegment(start.State)
	if _, err := flow.VerifyState(tampered); !errors.Is(err, ErrFlowStateSignature) && !errors.Is(err, ErrFlowStateMalformed) {
		t.Fatalf("tampered state error = %v", err)
	}
}

func TestFlowRejectsExpiredState(t *testing.T) {
	t.Parallel()

	now := time.Unix(1700000000, 0)
	flow := newTestFlow(t, now)
	start, err := flow.Start("/")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	flow.now = func() time.Time { return now.Add(10*time.Minute + time.Second) }
	if _, err := flow.VerifyState(start.State); !errors.Is(err, ErrFlowStateExpired) {
		t.Fatalf("expired state error = %v", err)
	}
}

func TestFlowConfigAndReturnToValidation(t *testing.T) {
	t.Parallel()

	if _, err := NewFlow(FlowConfig{PublicHost: "https://uc.example.test", ClientID: "kd.ops", RedirectURI: "https://app.example.test/callback", StateSecret: []byte("short")}); !errors.Is(err, ErrFlowConfigInvalid) {
		t.Fatalf("short secret error = %v", err)
	}
	for _, value := range []string{"", "next", "https://evil.example.test/", "//evil.example.test/", "/\\evil.example.test", "/bad\npath"} {
		if err := ValidateReturnTo(value); !errors.Is(err, ErrFlowReturnToInvalid) {
			t.Fatalf("return_to %q error = %v", value, err)
		}
	}
	for _, value := range []string{"/", "/admin", "/admin?tab=users#top"} {
		if err := ValidateReturnTo(value); err != nil {
			t.Fatalf("return_to %q should be valid: %v", value, err)
		}
	}
}

func TestFlowFinishRequiresStableSubject(t *testing.T) {
	t.Parallel()

	flow := newTestFlow(t, time.Unix(1700000000, 0))
	start, err := flow.Start("/")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	exchanger := &fakeCodeExchanger{accessToken: "atk", userInfo: UCUserInfo{}}
	if _, err := flow.Finish(context.Background(), exchanger, "code", start.State, start.Nonce); !errors.Is(err, ErrFlowIdentityMissing) {
		t.Fatalf("missing identity error = %v", err)
	}
}

func TestIdentityFromUserInfoFallbacks(t *testing.T) {
	t.Parallel()

	identity := IdentityFromUserInfo(UCUserInfo{
		OpenID:      "open-1",
		UnionID:     "union-1",
		DisplayName: "Display",
		Email:       "ops@example.test",
		AvatarURL:   "avatar-url",
	})
	if identity.Subject != "union-1" || identity.DisplayName != "Display" || identity.Email != "ops@example.test" || identity.AvatarURL != "avatar-url" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	identity = IdentityFromUserInfo(UCUserInfo{OpenID: "open-only"})
	if identity.Subject != "open-only" {
		t.Fatalf("subject = %q", identity.Subject)
	}
	identity = IdentityFromUserInfo(UCUserInfo{OpenID: "open-1", UnionID: "union-1", InternalSubject: "subject-1"})
	if identity.Subject != "subject-1" {
		t.Fatalf("internal subject = %q", identity.Subject)
	}
}

func newTestFlow(t *testing.T, now time.Time) *Flow {
	t.Helper()
	flow, err := NewFlow(FlowConfig{
		PublicHost:  "https://uc.example.test",
		ClientID:    "kd.ops",
		RedirectURI: "https://bbs.example.test/internal-auth/callback",
		StateSecret: []byte("0123456789abcdef0123456789abcdef"),
	})
	if err != nil {
		t.Fatalf("new flow: %v", err)
	}
	flow.now = func() time.Time { return now }
	return flow
}

type fakeCodeExchanger struct {
	accessToken   string
	userInfo      UCUserInfo
	exchangeErr   error
	userInfoErr   error
	code          string
	redirectURI   string
	expireIn      int
	userInfoToken string
	exchangeCalls int
}

func (fake *fakeCodeExchanger) ExchangeCode(_ context.Context, accessCode, redirectURI string, expireIn int) (string, error) {
	fake.exchangeCalls++
	fake.code = accessCode
	fake.redirectURI = redirectURI
	fake.expireIn = expireIn
	if fake.exchangeErr != nil {
		return "", fake.exchangeErr
	}
	return fake.accessToken, nil
}

func (fake *fakeCodeExchanger) UserInfo(_ context.Context, accessToken string) (UCUserInfo, error) {
	fake.userInfoToken = accessToken
	if fake.userInfoErr != nil {
		return UCUserInfo{}, fake.userInfoErr
	}
	return fake.userInfo, nil
}
