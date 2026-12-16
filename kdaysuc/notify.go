package kdaysuc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var ErrNotifyUnavailable = errors.New("kdays uc notify service unavailable")

type NotifyConfig struct {
	Host           string        `yaml:"host"`
	ClientID       string        `yaml:"client_id"`
	MasterSecret   string        `yaml:"master_secret"`
	TimeoutSeconds int           `yaml:"timeout_seconds"`
	Timeout        time.Duration `yaml:"-"`
}

type NotifyClient struct {
	cfg        NotifyConfig
	httpClient *http.Client
}

type NotifyPreferenceUpdate struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
}

type NotifyDeviceRequest struct {
	DeviceUID   string `json:"device_uid"`
	Platform    string `json:"platform"`
	Provider    string `json:"provider"`
	Token       string `json:"token"`
	Environment string `json:"environment"`
	BundleID    string `json:"bundle_id"`
	AppVersion  string `json:"app_version"`
}

type NotifySettings struct {
	ClientID string             `json:"clientId"`
	OpenID   string             `json:"openId"`
	Items    []NotifyPreference `json:"items"`
	Devices  []NotifyDevice     `json:"devices"`
}

type NotifyPreference struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	ParentKey        string   `json:"parent_key"`
	DefaultEnabled   bool     `json:"default_enabled"`
	Required         bool     `json:"required"`
	ChannelID        string   `json:"channel_id"`
	EventTypes       []string `json:"event_types"`
	SortOrder        int      `json:"sort_order"`
	Status           int      `json:"status"`
	Enabled          bool     `json:"enabled"`
	UserEnabled      bool     `json:"user_enabled"`
	EffectiveEnabled bool     `json:"effective_enabled"`
	Editable         bool     `json:"editable"`
}

type NotifyDevice struct {
	ID          int     `json:"id"`
	DeviceUID   string  `json:"device_uid"`
	Platform    string  `json:"platform"`
	Provider    string  `json:"provider"`
	Environment string  `json:"environment"`
	BundleID    string  `json:"bundle_id"`
	AppVersion  string  `json:"app_version"`
	Enabled     bool    `json:"enabled"`
	LastSeenAt  *string `json:"last_seen_at,omitempty"`
	RevokedAt   *string `json:"revoked_at,omitempty"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

type NotifyMessage struct {
	Channel   string `json:"channel"`
	OpenID    string `json:"open_id,omitempty"`
	EventType string `json:"event_type"`
	EventBody any    `json:"event_body,omitempty"`
	TS        int64  `json:"ts,omitempty"`
	MsgSeq    string `json:"msg_seq,omitempty"`
	Realtime  bool   `json:"realtime"`
}

// Per-message statuses reported by UC in NotifyPushBatchResult.Results.
const (
	NotifyPushStatusQueued     = "queued"
	NotifyPushStatusSuppressed = "suppressed"
	NotifyPushStatusRejected   = "rejected"
)

// NotifyPushBatchResult is UC's answer to a push batch. An OK envelope only
// means the request was valid; whether each message was queued for delivery
// is in Results. Older UC versions return only the counts.
type NotifyPushBatchResult struct {
	AcceptedCount int                       `json:"accepted_count"`
	QueuedCount   int                       `json:"queued_count"`
	PlatformCount int                       `json:"platform_count"`
	QueueDepth    int                       `json:"queue_depth"`
	Results       []NotifyPushMessageResult `json:"results"`
}

// NotifyPushMessageResult is the outcome of one message; Index is its
// position in the request.
type NotifyPushMessageResult struct {
	Index  int    `json:"index"`
	MsgSeq string `json:"msg_seq"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type NotifyUserPreferences struct {
	ClientID string             `json:"client_id"`
	OpenID   string             `json:"open_id"`
	Items    []NotifyPreference `json:"items"`
}

type NotifyUserDevices struct {
	ClientID string         `json:"client_id"`
	OpenID   string         `json:"open_id"`
	Items    []NotifyDevice `json:"items"`
}

type notifyEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func NewNotifyClient(cfg NotifyConfig) *NotifyClient {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &NotifyClient{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (client *NotifyClient) Enabled() bool {
	return client != nil &&
		strings.TrimSpace(client.cfg.Host) != "" &&
		strings.TrimSpace(client.cfg.ClientID) != "" &&
		strings.TrimSpace(client.cfg.MasterSecret) != ""
}

func (client *NotifyClient) Settings(ctx context.Context, openID string) (*NotifySettings, error) {
	preferences, err := client.UserPreferences(ctx, openID)
	if err != nil {
		return nil, err
	}
	devices, err := client.UserDevices(ctx, openID)
	if err != nil {
		return nil, err
	}

	return &NotifySettings{
		ClientID: firstNonEmpty(preferences.ClientID, devices.ClientID, strings.TrimSpace(client.cfg.ClientID)),
		OpenID:   firstNonEmpty(preferences.OpenID, devices.OpenID, strings.TrimSpace(openID)),
		Items:    preferences.Items,
		Devices:  devices.Items,
	}, nil
}

func (client *NotifyClient) UserPreferences(ctx context.Context, openID string) (*NotifyUserPreferences, error) {
	payload, err := client.userPayload(openID, nil)
	if err != nil {
		return nil, err
	}

	var preferences NotifyUserPreferences
	if err := client.requestJSON(ctx, http.MethodPost, "/api/v1/notify/user/preferences", payload, &preferences); err != nil {
		return nil, err
	}
	return &preferences, nil
}

func (client *NotifyClient) UpdateUserPreferences(ctx context.Context, openID string, items []NotifyPreferenceUpdate) (*NotifySettings, error) {
	payload, err := client.userPayload(openID, map[string]any{"items": items})
	if err != nil {
		return nil, err
	}

	var preferences NotifyUserPreferences
	if err := client.requestJSON(ctx, http.MethodPut, "/api/v1/notify/user/preferences", payload, &preferences); err != nil {
		return nil, err
	}

	devices, err := client.UserDevices(ctx, openID)
	if err != nil {
		return nil, err
	}
	return &NotifySettings{
		ClientID: firstNonEmpty(preferences.ClientID, devices.ClientID, strings.TrimSpace(client.cfg.ClientID)),
		OpenID:   firstNonEmpty(preferences.OpenID, devices.OpenID, strings.TrimSpace(openID)),
		Items:    preferences.Items,
		Devices:  devices.Items,
	}, nil
}

func (client *NotifyClient) UserDevices(ctx context.Context, openID string) (*NotifyUserDevices, error) {
	payload, err := client.userPayload(openID, nil)
	if err != nil {
		return nil, err
	}

	var devices NotifyUserDevices
	if err := client.requestJSON(ctx, http.MethodPost, "/api/v1/notify/user/devices", payload, &devices); err != nil {
		return nil, err
	}
	return &devices, nil
}

func (client *NotifyClient) RegisterUserDevice(ctx context.Context, openID string, device NotifyDeviceRequest) error {
	payload, err := client.userPayload(openID, map[string]any{
		"device_uid":  strings.TrimSpace(device.DeviceUID),
		"platform":    strings.TrimSpace(device.Platform),
		"provider":    strings.TrimSpace(device.Provider),
		"token":       strings.TrimSpace(device.Token),
		"environment": strings.TrimSpace(device.Environment),
		"bundle_id":   strings.TrimSpace(device.BundleID),
		"app_version": strings.TrimSpace(device.AppVersion),
	})
	if err != nil {
		return err
	}

	return client.requestJSON(ctx, http.MethodPost, "/api/v1/notify/user/devices/register", payload, nil)
}

func (client *NotifyClient) DeleteUserDevice(ctx context.Context, openID string, deviceUID string) error {
	payload, err := client.userPayload(openID, map[string]any{
		"device_uid": strings.TrimSpace(deviceUID),
	})
	if err != nil {
		return err
	}

	return client.requestJSON(ctx, http.MethodPost, "/api/v1/notify/user/devices/delete", payload, nil)
}

func (client *NotifyClient) PushBatch(ctx context.Context, messages []NotifyMessage) error {
	_, err := client.PushBatchResult(ctx, messages)
	return err
}

// PushBatchResult sends a push batch and returns UC's per-message outcome.
// A nil error does not mean every message was queued; check Results.
func (client *NotifyClient) PushBatchResult(ctx context.Context, messages []NotifyMessage) (*NotifyPushBatchResult, error) {
	if !client.Enabled() {
		return nil, ErrNotifyUnavailable
	}
	payload := map[string]any{
		"client_id":     strings.TrimSpace(client.cfg.ClientID),
		"master_secret": strings.TrimSpace(client.cfg.MasterSecret),
		"messages":      messages,
	}
	var result NotifyPushBatchResult
	if err := client.requestJSON(ctx, http.MethodPost, "/api/v1/notify/push/batch", payload, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// Result returns UC's outcome for the message at request position index,
// matching by index first and then by msgSeq. ok is false when UC did not
// report the message.
func (result *NotifyPushBatchResult) Result(index int, msgSeq string) (item NotifyPushMessageResult, ok bool) {
	if result == nil {
		return NotifyPushMessageResult{}, false
	}
	for _, item := range result.Results {
		if item.Index == index && (item.MsgSeq == "" || msgSeq == "" || item.MsgSeq == msgSeq) {
			item.Status = strings.TrimSpace(item.Status)
			return item, true
		}
	}
	if msgSeq == "" {
		return NotifyPushMessageResult{}, false
	}
	for _, item := range result.Results {
		if item.MsgSeq == msgSeq {
			item.Status = strings.TrimSpace(item.Status)
			return item, true
		}
	}
	return NotifyPushMessageResult{}, false
}

func (client *NotifyClient) userPayload(openID string, extra map[string]any) (map[string]any, error) {
	if !client.Enabled() {
		return nil, ErrNotifyUnavailable
	}
	openID = strings.TrimSpace(openID)
	if openID == "" {
		return nil, errors.New("kdays uc notify open_id is required")
	}

	payload := map[string]any{
		"client_id":     strings.TrimSpace(client.cfg.ClientID),
		"master_secret": strings.TrimSpace(client.cfg.MasterSecret),
		"open_id":       openID,
	}
	for key, value := range extra {
		payload[key] = value
	}
	return payload, nil
}

func (client *NotifyClient) requestJSON(ctx context.Context, method string, path string, payload any, target any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !client.Enabled() {
		return ErrNotifyUnavailable
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(client.cfg.Host, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("kdays uc notify network error: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return fmt.Errorf("kdays uc notify read response: %w", err)
	}

	var envelope notifyEnvelope
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return fmt.Errorf("kdays uc notify invalid json response: http_status=%d: %w", resp.StatusCode, err)
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || envelope.Code != 0 {
		msg := strings.TrimSpace(envelope.Msg)
		if msg == "" {
			msg = "kdays_uc_notify_error"
		}
		return fmt.Errorf("kdays uc notify %s failed: http_status=%d code=%d msg=%s", path, resp.StatusCode, envelope.Code, msg)
	}
	if target != nil && len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		if err := json.Unmarshal(envelope.Data, target); err != nil {
			return fmt.Errorf("kdays uc notify parse response: %w", err)
		}
	}
	return nil
}
