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
			writeNotifyJSON(w, `null`)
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
	if err := client.PushBatch(context.Background(), []NotifyMessage{{
		Channel:   "private",
		OpenID:    "openid-1",
		EventType: "app.wenku.update",
		EventBody: map[string]any{"title": "文库更新"},
		TS:        1700000000,
		MsgSeq:    "wenku_daily_1",
		Realtime:  false,
	}}); err != nil {
		t.Fatalf("push batch: %v", err)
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

func writeNotifyJSON(w http.ResponseWriter, data string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":` + data + `}`))
}
