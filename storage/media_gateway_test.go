package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMediaGatewayDiskSaveGetExistsDeleteAndURL(t *testing.T) {
	ctx := context.Background()
	objects := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer app-1:s3cret" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v1/objects/upload":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if got := r.FormValue("library"); got != "avatar" {
				t.Errorf("library = %q, want avatar", got)
			}
			if got := r.FormValue("overwrite"); got != "true" {
				t.Errorf("overwrite = %q, want true", got)
			}
			file, hdr, err := r.FormFile("file")
			if err != nil {
				writeMediaGatewayTestError(w, http.StatusBadRequest, "file required")
				return
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil {
				writeMediaGatewayTestError(w, http.StatusBadRequest, err.Error())
				return
			}
			key := r.FormValue("key")
			if key == "" {
				writeMediaGatewayTestError(w, http.StatusBadRequest, "key required")
				return
			}
			objects[key] = data
			writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{
				"library":     "avatar",
				"key":         key,
				"size":        len(data),
				"sha256":      "abc123",
				"status":      "ready",
				"gateway_url": "https://avatar.example.test/" + key,
			})
			if hdr.Filename == "" {
				t.Errorf("upload filename should not be empty")
			}
		case "/v1/objects/download":
			var req struct {
				Library string `json:"library"`
				Key     string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeMediaGatewayTestError(w, http.StatusBadRequest, err.Error())
				return
			}
			data, ok := objects[req.Key]
			if !ok || req.Library != "avatar" {
				writeMediaGatewayTestError(w, http.StatusNotFound, "not found")
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case "/v1/objects/exists":
			var req struct {
				Library string `json:"library"`
				Key     string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeMediaGatewayTestError(w, http.StatusBadRequest, err.Error())
				return
			}
			_, ok := objects[req.Key]
			status := "ready"
			if !ok {
				status = ""
			}
			writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{"exists": ok, "status": status})
		case "/v1/objects/delete":
			var req struct {
				Library string `json:"library"`
				Key     string `json:"key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeMediaGatewayTestError(w, http.StatusBadRequest, err.Error())
				return
			}
			if _, ok := objects[req.Key]; !ok {
				writeMediaGatewayTestError(w, http.StatusNotFound, "not found")
				return
			}
			delete(objects, req.Key)
			writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{"deleted": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	disk := NewMediaGatewayDisk(DiskConfig{
		PublicBaseURL: "https://avatar.example.test/",
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "avatar",
		},
	}, 1024)
	disk.httpClient = server.Client()

	info, err := disk.SaveBytes(ctx, []byte("hello"), "text/plain", SaveOptions{
		Filename:     "202605/face.png",
		OriginalName: "face.png",
		Overwrite:    true,
	})
	if err != nil {
		t.Fatalf("save bytes: %v", err)
	}
	if info.Path != "202605/face.png" {
		t.Fatalf("path = %q, want 202605/face.png", info.Path)
	}
	if info.URL != "https://avatar.example.test/202605/face.png" {
		t.Fatalf("url = %q", info.URL)
	}
	if info.Checksum != "abc123" || info.Size != 5 {
		t.Fatalf("checksum/size = %q/%d", info.Checksum, info.Size)
	}
	if got := disk.URL(info.Path, WithSize("s")); got != "https://avatar.example.test/202605/face.png!s" {
		t.Fatalf("sized url = %q", got)
	}

	got, err := disk.Get(ctx, info.Path)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("get data = %q, want hello", got)
	}
	exists, err := disk.Exists(ctx, info.Path)
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if !exists {
		t.Fatalf("expected object to exist")
	}
	if err := disk.Delete(ctx, info.Path); err != nil {
		t.Fatalf("delete: %v", err)
	}
	exists, err = disk.Exists(ctx, info.Path)
	if err != nil {
		t.Fatalf("exists after delete: %v", err)
	}
	if exists {
		t.Fatalf("expected object to be gone")
	}
	if err := disk.Delete(ctx, info.Path); err != nil {
		t.Fatalf("delete missing should succeed, got %v", err)
	}
	if _, err := disk.OpenPath(info.Path); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("open path error = %v, want ErrUnsupported", err)
	}
}

func TestMediaGatewayDiskRejectsTooLargeAndMissingConfig(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeMediaGatewayTestError(w, http.StatusBadRequest, "file too large")
	}))
	t.Cleanup(server.Close)

	disk := NewMediaGatewayDisk(DiskConfig{
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "avatar",
		},
	}, 4)
	disk.httpClient = server.Client()

	if _, err := disk.SaveBytes(ctx, []byte("hello"), "text/plain", SaveOptions{Filename: "a.txt"}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("local too large error = %v, want ErrTooLarge", err)
	}
	if _, err := disk.SaveStream(ctx, strings.NewReader("hello"), "", SaveOptions{Filename: "a.txt", MaxBytes: 4}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("stream too large error = %v, want ErrTooLarge", err)
	}

	unready := NewMediaGatewayDisk(DiskConfig{}, 0)
	if _, err := unready.SaveBytes(ctx, []byte("x"), "", SaveOptions{Filename: "x.txt"}); err == nil {
		t.Fatalf("expected missing config error")
	}

	disk.maxUploadSize = 0
	if _, err := disk.SaveBytes(ctx, []byte("hello"), "text/plain", SaveOptions{Filename: "a.txt"}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("gateway too large error = %v, want ErrTooLarge", err)
	}
}

func TestMediaGatewayDiskExistsTreatsDeletedAsMissing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{"exists": true, "status": "deleted"})
	}))
	t.Cleanup(server.Close)
	disk := NewMediaGatewayDisk(DiskConfig{
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "avatar",
		},
	}, 0)
	disk.httpClient = server.Client()

	exists, err := disk.Exists(context.Background(), "202605/gone.png")
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if exists {
		t.Fatalf("deleted objects should not exist")
	}
}

func TestManagerWiresMediaGatewayBackend(t *testing.T) {
	manager := NewManager(Config{
		DefaultDisk: DiskAvatar,
		Disks: map[string]DiskConfig{
			DiskAvatar: {
				Backend:       "media-gateway",
				PublicBaseURL: "https://avatar.example.test/",
				MediaGateway: MediaGatewayConfig{
					APIHost: "http://127.0.0.1:4070",
					AppID:   "app-1",
					Secret:  "s3cret",
					Library: "avatar",
				},
			},
		},
	})
	disk, ok := manager.Disk(DiskAvatar).(*MediaGatewayDisk)
	if !ok {
		t.Fatalf("disk type = %T, want *MediaGatewayDisk", manager.Disk(DiskAvatar))
	}
	if disk.library != "avatar" || disk.apiHost != "http://127.0.0.1:4070" {
		t.Fatalf("unexpected disk config: %+v", disk)
	}
	if got := manager.URL(DiskAvatar, "u/a.png", WithSize("s")); got != "https://avatar.example.test/u/a.png!s" {
		t.Fatalf("url = %q", got)
	}

	aliased := NewManager(Config{
		Disks: map[string]DiskConfig{
			"files": {Backend: "mediagateway", MediaGateway: MediaGatewayConfig{APIHost: "http://gw", AppID: "a", Secret: "b", Library: "gdb-attach"}},
		},
	})
	if _, ok := aliased.Disk("files").(*MediaGatewayDisk); !ok {
		t.Fatalf("mediagateway alias should wire *MediaGatewayDisk")
	}
}

func TestMediaGatewayDiskGeneratesKeyLikeOtherBackends(t *testing.T) {
	var gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotKey = r.FormValue("key")
		writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{
			"library": "avatar",
			"key":     gotKey,
			"size":    4,
			"sha256":  "deadbeef",
			"status":  "ready",
		})
	}))
	t.Cleanup(server.Close)
	disk := NewMediaGatewayDisk(DiskConfig{
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "avatar",
		},
	}, 0)
	disk.httpClient = server.Client()

	info, err := disk.SaveBytes(context.Background(), []byte("data"), "text/plain", SaveOptions{
		UID:          "u9",
		OriginalName: "Avatar.PNG",
		Now:          time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC),
		Dir:          "avatar",
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !strings.HasPrefix(gotKey, "avatar/202605/u9_") || !strings.HasSuffix(gotKey, ".png") {
		t.Fatalf("generated key = %q", gotKey)
	}
	if info.Path != gotKey {
		t.Fatalf("path = %q, want %q", info.Path, gotKey)
	}
}

func writeMediaGatewayTestJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeMediaGatewayTestError(w http.ResponseWriter, status int, msg string) {
	writeMediaGatewayTestJSON(w, status, map[string]string{"error": msg})
}

func TestMaxBytesWriterAllowsExactLimit(t *testing.T) {
	var buf bytes.Buffer
	w := &maxBytesWriter{w: &buf, limit: 5}
	if _, err := w.Write([]byte("hel")); err != nil {
		t.Fatalf("first write: %v", err)
	}
	n, err := w.Write([]byte("lo!!!"))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("second write error = %v, want ErrTooLarge", err)
	}
	if n != 2 {
		t.Fatalf("accepted %d extra-limit bytes, want 2", n)
	}
	if buf.String() != "hello" {
		t.Fatalf("buf = %q, want hello", buf.String())
	}
}

func TestMediaGatewaySignedURL(t *testing.T) {
	var getURLPayload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/objects/get-url" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer app-1:s3cret" {
			t.Errorf("authorization = %q", got)
		}
		payload := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		getURLPayload = payload
		writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{
			"url": "https://gw.example.com/bbs-attach/a/b.zip?expired=1&sk=xyz",
		})
	}))
	defer server.Close()

	disk := NewMediaGatewayDisk(DiskConfig{
		Backend:       "media_gateway",
		PublicBaseURL: "https://nico.example.com/",
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "bbs-attach",
		},
	}, 1<<20)
	ctx := context.Background()

	// 图片扩展名与目录前缀走公开域名，不请求签名。
	for _, key := range []string{"2026/a.png", "2026/b.JPG", "2026/c.webp", "emotion"} {
		url := disk.URL(key)
		got, err := disk.SignedURL(ctx, key)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got != url || !strings.HasPrefix(got, "https://nico.example.com/") {
			t.Fatalf("%s: signed = %q, public = %q", key, got, url)
		}
	}
	if getURLPayload != nil {
		t.Fatal("image paths must not call get-url")
	}

	// 非图片扩展名请求网关签名，转发 suffix 与 sign_ttl。
	got, err := disk.SignedURL(ctx, "2026/report.zip", WithSize("t"), WithSignTTL(600))
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://gw.example.com/bbs-attach/a/b.zip?expired=1&sk=xyz" {
		t.Fatalf("signed url = %q", got)
	}
	if getURLPayload["key"] != "2026/report.zip" || getURLPayload["library"] != "bbs-attach" ||
		getURLPayload["via"] != "gateway" || getURLPayload["suffix"] != "t" || getURLPayload["sign_ttl"] != float64(600) {
		t.Fatalf("get-url payload = %#v", getURLPayload)
	}

	// 缺省不传 suffix/sign_ttl。
	_, err = disk.SignedURL(ctx, "2026/doc.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if getURLPayload["suffix"] != nil || getURLPayload["sign_ttl"] != nil {
		t.Fatalf("default payload = %#v", getURLPayload)
	}
}

func TestMediaGatewaySignedURLFailsClosed(t *testing.T) {
	var requestCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		writeMediaGatewayTestError(w, http.StatusForbidden, "sign forbidden")
	}))
	defer server.Close()

	disk := NewMediaGatewayDisk(DiskConfig{
		Backend:       "media_gateway",
		PublicBaseURL: "https://nico.example.com/",
		MediaGateway: MediaGatewayConfig{
			APIHost: server.URL,
			AppID:   "app-1",
			Secret:  "s3cret",
			Library: "bbs-attach",
		},
	}, 1<<20)

	if _, err := disk.SignedURL(context.Background(), "a/b.zip"); err == nil {
		t.Fatal("signing failure must fail closed")
	} else if !strings.Contains(err.Error(), "sign forbidden") {
		t.Fatalf("err = %v", err)
	}
	if requestCount != 1 {
		t.Fatalf("requests = %d", requestCount)
	}

	// 空 url 同样失败。
	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeMediaGatewayTestJSON(w, http.StatusOK, map[string]any{"url": ""})
	}))
	defer server2.Close()
	disk2 := NewMediaGatewayDisk(DiskConfig{
		Backend:       "media_gateway",
		PublicBaseURL: "https://nico.example.com/",
		MediaGateway: MediaGatewayConfig{
			APIHost: server2.URL, AppID: "app-1", Secret: "s3cret", Library: "bbs-attach",
		},
	}, 1<<20)
	if _, err := disk2.SignedURL(context.Background(), "a/b.zip"); err == nil {
		t.Fatal("empty url must fail closed")
	}
}
