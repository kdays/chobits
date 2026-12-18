package kdaysuc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNotifyClientSettingsAndDevices(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["client_id"] != "kd.bbs" || body["master_secret"] != "secret" || body["open_id"] != "openid-1" {
			t.Fatalf("unexpected auth payload: %#v", body)
		}

		switch r.URL.Path {
		case "/api/v1/notify/user/preferences":
			if r.Method != http.MethodPost {
				t.Fatalf("preferences method = %s, want POST", r.Method)
			}
			writeNotifyJSON(w, `{"client_id":"kd.bbs","open_id":"openid-1","items":[{"key":"app.wenku.update","title":"文库更新","enabled":true}]}`)
		case "/api/v1/notify/user/devices":
			if r.Method != http.MethodPost {
				t.Fatalf("devices method = %s, want POST", r.Method)
			}
			writeNotifyJSON(w, `{"client_id":"kd.bbs","open_id":"openid-1","items":[{"id":1,"device_uid":"ios-device","platform":"ios","provider":"apns","enabled":true}]}`)
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewNotifyClient(NotifyConfig{
		Host:         server.URL,
		ClientID:     "kd.bbs",
		MasterSecret: "secret",
		Timeout:      time.Second,
	})

	settings, err := client.Settings(context.Background(), "openid-1")
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	if settings.ClientID != "kd.bbs" || settings.OpenID != "openid-1" {
		t.Fatalf("settings id = %q/%q", settings.ClientID, settings.OpenID)
	}
	if len(settings.Items) != 1 || settings.Items[0].Key != "app.wenku.update" {
		t.Fatalf("settings items = %#v", settings.Items)
	}
	if len(settings.Devices) != 1 || settings.Devices[0].DeviceUID != "ios-device" {
		t.Fatalf("settings devices = %#v", settings.Devices)
	}
}

func TestNotifyClientUpdateRegisterDeleteAndPushBatch(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		seen[r.Method+" "+r.URL.Path] = true

		switch r.URL.Path {
		case "/api/v1/notify/user/preferences":
			if r.Method != http.MethodPut {
				t.Fatalf("update preferences method = %s, want PUT", r.Method)
			}
			items, ok := body["items"].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("preferences items = %#v", body["items"])
			}
			writeNotifyJSON(w, `{"client_id":"kd.bbs","open_id":"openid-1","items":[{"key":"app.wenku.update","enabled":false}]}`)
		case "/api/v1/notify/user/devices":
			if r.Method != http.MethodPost {
				t.Fatalf("devices method = %s, want POST", r.Method)
			}
			writeNotifyJSON(w, `{"client_id":"kd.bbs","open_id":"openid-1","items":[]}`)
		case "/api/v1/notify/user/devices/register":
			if body["device_uid"] != "device-1" || body["token"] != "push-token" {
				t.Fatalf("register body = %#v", body)
			}
			writeNotifyJSON(w, `null`)
		case "/api/v1/notify/user/devices/delete":
			if body["device_uid"] != "device-1" {
				t.Fatalf("delete body = %#v", body)
			}
			writeNotifyJSON(w, `null`)
		case "/api/v1/notify/push/batch":
			messages, ok := body["messages"].([]any)
			if !ok || len(messages) != 1 {
				t.Fatalf("messages = %#v", body["messages"])
			}
			message, ok := messages[0].(map[string]any)
			if !ok || message["open_id"] != "openid-1" || message["event_type"] != "app.wenku.update" {
				t.Fatalf("message = %#v", messages[0])
			}
			if message["realtime"] != false {
				t.Fatalf("realtime = %#v, want false", message["realtime"])
			}
			writeNotifyJSON(w, `{"accepted_count":1,"queued_count":0,"platform_count":1,"results":[{"index":0,"msg_seq":"wenku_daily_1","status":"queued"}]}`)
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewNotifyClient(NotifyConfig{
		Host:         server.URL,
		ClientID:     "kd.bbs",
		MasterSecret: "secret",
		Timeout:      time.Second,
	})

	_, err := client.UpdateUserPreferences(context.Background(), "openid-1", []NotifyPreferenceUpdate{
		{Key: "app.wenku.update", Enabled: false},
	})
	if err != nil {
		t.Fatalf("update preferences: %v", err)
	}
	if err := client.RegisterUserDevice(context.Background(), "openid-1", NotifyDeviceRequest{
		DeviceUID: "device-1",
		Platform:  "ios",
		Provider:  "apns",
		Token:     "push-token",
	}); err != nil {
		t.Fatalf("register device: %v", err)
	}
	if err := client.DeleteUserDevice(context.Background(), "openid-1", "device-1"); err != nil {
		t.Fatalf("delete device: %v", err)
	}
	result, err := client.PushBatchResult(context.Background(), []NotifyMessage{{
		Channel:   "private",
		OpenID:    "openid-1",
		EventType: "app.wenku.update",
		EventBody: map[string]any{"title": "文库更新"},
		TS:        1700000000,
		MsgSeq:    "wenku_daily_1",
		Realtime:  false,
	}})
	if err != nil {
		t.Fatalf("push batch: %v", err)
	}
	if result.PlatformCount != 1 || !isQueued(result, 0, "wenku_daily_1") {
		t.Fatalf("push batch result = %#v", result)
	}

	for _, key := range []string{
		"PUT /api/v1/notify/user/preferences",
		"POST /api/v1/notify/user/devices",
		"POST /api/v1/notify/user/devices/register",
		"POST /api/v1/notify/user/devices/delete",
		"POST /api/v1/notify/push/batch",
	} {
		if !seen[key] {
			t.Fatalf("missing request %s", key)
		}
	}
}

func isQueued(result *NotifyPushBatchResult, index int, msgSeq string) bool {
	item, ok := result.Result(index, msgSeq)
	return ok && item.Status == NotifyPushStatusQueued
}

func TestNotifyPushBatchResultLookup(t *testing.T) {
	t.Parallel()

	result := &NotifyPushBatchResult{Results: []NotifyPushMessageResult{
		{Index: 0, MsgSeq: "a", Status: NotifyPushStatusQueued},
		{Index: 1, MsgSeq: "b", Status: NotifyPushStatusSuppressed},
		{Index: 5, MsgSeq: "c", Status: NotifyPushStatusRejected, Reason: "queue_full"},
	}}
	cases := []struct {
		index  int
		msgSeq string
		want   string
	}{
		{0, "a", NotifyPushStatusQueued},
		{1, "b", NotifyPushStatusSuppressed},
		{2, "c", NotifyPushStatusRejected},
		{3, "missing", ""},
		{0, "b", NotifyPushStatusSuppressed},
	}
	for _, tc := range cases {
		item, ok := result.Result(tc.index, tc.msgSeq)
		if item.Status != tc.want || ok != (tc.want != "") {
			t.Fatalf("Result(%d, %q) = %q/%v, want %q", tc.index, tc.msgSeq, item.Status, ok, tc.want)
		}
	}
	if item, _ := result.Result(2, "c"); item.Reason != "queue_full" {
		t.Fatalf("reason = %q, want queue_full", item.Reason)
	}
	if _, ok := (*NotifyPushBatchResult)(nil).Result(0, "a"); ok {
		t.Fatal("nil result must report nothing")
	}
}

func TestNotifyPushBatchBusinessErrorInHTTP200(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":-10,"msg":"通知队列已满，请稍后再试"}`))
	}))
	defer server.Close()

	client := NewNotifyClient(NotifyConfig{Host: server.URL, ClientID: "kd.bbs", MasterSecret: "secret", Timeout: time.Second})
	result, err := client.PushBatchResult(context.Background(), []NotifyMessage{{Channel: "private", OpenID: "o", EventType: "app.wenku.update"}})
	if err == nil || result != nil {
		t.Fatalf("business error in HTTP 200 must fail, got result=%#v err=%v", result, err)
	}
}

func writeNotifyJSON(w http.ResponseWriter, data string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":` + data + `}`))
}
