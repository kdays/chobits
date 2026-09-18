package apppolicy

import (
	"testing"
	"time"
)

func TestVerifySignAndCheckRequest(t *testing.T) {
	t.Parallel()

	secret := "resource-secret"
	body := `{"fid":1}`
	now := time.Unix(1_800_000_000, 0)
	ts := "1800000000"
	good := SignSHA1(secret, body, ts)

	if err := VerifySign(secret, body, ts, good, now, DefaultSignSkew); err != nil {
		t.Fatalf("good sign: %v", err)
	}
	if err := VerifySign(secret, body, ts, "deadbeef", now, DefaultSignSkew); err != ErrBadSign {
		t.Fatalf("bad sign err=%v want %v", err, ErrBadSign)
	}
	if err := VerifySign(secret, body, "1799999699", good, now, DefaultSignSkew); err != ErrSignExpired {
		t.Fatalf("expired err=%v want %v", err, ErrSignExpired)
	}
	if err := VerifySign(secret, body, "", "", now, DefaultSignSkew); err != ErrMissingSign {
		t.Fatalf("missing err=%v want %v", err, ErrMissingSign)
	}

	entry := &Entry{
		ClientID: "app.demo",
		Secret:   secret,
		Mode:     ModeAllowlist,
		Rules:    []PathRule{{Methods: []string{"POST"}, Path: "/api/topic/info"}},
	}
	if err := CheckRequest(entry, "POST", "/api/topic/info", body, ts, good, now, DefaultSignSkew); err != nil {
		t.Fatalf("signed allow: %v", err)
	}
	if err := CheckRequest(entry, "POST", "/api/manage/delete", body, ts, good, now, DefaultSignSkew); err != ErrPathDenied {
		t.Fatalf("path err=%v want %v", err, ErrPathDenied)
	}

	skip := &Entry{ClientID: "bbs-web", SkipSign: true, Mode: ModeFull}
	if err := CheckRequest(skip, "POST", "/api/topic/info", body, "", "", now, DefaultSignSkew); err != nil {
		t.Fatalf("skip_sign: %v", err)
	}

	noskip := &Entry{ClientID: "ios", Secret: secret, SkipSign: false, Mode: ModeFull}
	if err := CheckRequest(noskip, "POST", "/api/topic/info", body, "", "", now, DefaultSignSkew); err != ErrMissingSign {
		t.Fatalf("required sign err=%v want %v", err, ErrMissingSign)
	}
	if err := CheckRequest(nil, "POST", "/api/topic/info", body, ts, good, now, DefaultSignSkew); err != ErrUnknownKey {
		t.Fatalf("nil entry err=%v want %v", err, ErrUnknownKey)
	}
}

func TestSnapshotAliasLookup(t *testing.T) {
	t.Parallel()

	snap := &Snapshot{
		Service: "bbs",
		Entries: []Entry{{
			ClientID: "ios.kdays_client",
			UCAPIKey: "uc-ios-key",
			Secret:   "sec",
			Mode:     ModeFull,
			Keys:     []string{"canonical-resource-key", "8438872efd6a40c832b8c342d8f58789"},
		}},
	}
	snap.Index()
	if got := snap.Lookup("canonical-resource-key"); got == nil || got.ClientID != "ios.kdays_client" {
		t.Fatalf("canonical lookup = %#v", got)
	}
	if got := snap.Lookup("8438872efd6a40c832b8c342d8f58789"); got == nil || got.ClientID != "ios.kdays_client" {
		t.Fatalf("legacy alias lookup = %#v", got)
	}
	if got := snap.LookupByUCAPIKey("uc-ios-key"); got == nil || got.ClientID != "ios.kdays_client" {
		t.Fatalf("uc api key lookup = %#v", got)
	}
	if got := snap.Lookup("missing"); got != nil {
		t.Fatalf("missing key = %#v", got)
	}
}
