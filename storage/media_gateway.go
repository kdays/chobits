package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	mediaGatewayDefaultTimeout = 30 * time.Second
	mediaGatewayMaxErrorBytes  = 1 << 20
)

type MediaGatewayConfig struct {
	APIHost        string `yaml:"api_host"`
	AppID          string `yaml:"app_id"`
	Secret         string `yaml:"secret"`
	Library        string `yaml:"library"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
}

type MediaGatewayDisk struct {
	apiHost       string
	appID         string
	secret        string
	library       string
	publicBaseURL string
	maxUploadSize int64
	httpClient    *http.Client
}

type mediaGatewayObjectView struct {
	Library    string `json:"library"`
	Key        string `json:"key"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Status     string `json:"status"`
	GatewayURL string `json:"gateway_url"`
}

type mediaGatewayErrorBody struct {
	Error string `json:"error"`
}

func NewMediaGatewayDisk(cfg DiskConfig, maxUploadSize int64) *MediaGatewayDisk {
	timeout := mediaGatewayDefaultTimeout
	if cfg.MediaGateway.TimeoutSeconds > 0 {
		timeout = time.Duration(cfg.MediaGateway.TimeoutSeconds) * time.Second
	}
	return &MediaGatewayDisk{
		apiHost:       strings.TrimRight(strings.TrimSpace(cfg.MediaGateway.APIHost), "/"),
		appID:         strings.TrimSpace(cfg.MediaGateway.AppID),
		secret:        cfg.MediaGateway.Secret,
		library:       strings.TrimSpace(cfg.MediaGateway.Library),
		publicBaseURL: cfg.PublicBaseURL,
		maxUploadSize: maxUploadSize,
		httpClient:    &http.Client{Timeout: timeout},
	}
}

func (disk *MediaGatewayDisk) Get(ctx context.Context, objectPath string) ([]byte, error) {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return nil, err
	}
	resp, err := disk.postJSON(ctx, "/v1/objects/download", map[string]any{
		"library": disk.library,
		"key":     cleaned,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, disk.readError(resp)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	return data, nil
}

func (disk *MediaGatewayDisk) Put(ctx context.Context, objectPath string, data []byte) error {
	_, err := disk.SaveBytes(ctx, data, "", SaveOptions{
		Filename:  objectPath,
		Overwrite: true,
	})
	return err
}

func (disk *MediaGatewayDisk) SaveUpload(ctx context.Context, fileHeader *multipart.FileHeader, options SaveOptions) (*ObjectInfo, error) {
	ctx = ensureContext(ctx)
	if fileHeader == nil {
		return nil, ErrInvalidPath
	}
	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = disk.maxUploadSize
	}
	if maxBytes > 0 && fileHeader.Size > maxBytes {
		return nil, ErrTooLarge
	}

	source, err := fileHeader.Open()
	if err != nil {
		return nil, err
	}
	defer source.Close()

	contentType := fileHeader.Header.Get("Content-Type")
	if options.OriginalName == "" {
		options.OriginalName = fileHeader.Filename
	}
	return disk.SaveStream(ctx, source, contentType, options)
}

func (disk *MediaGatewayDisk) SaveBytes(ctx context.Context, data []byte, contentType string, options SaveOptions) (*ObjectInfo, error) {
	return disk.SaveStream(ctx, bytes.NewReader(data), contentType, options)
}

func (disk *MediaGatewayDisk) SaveStream(ctx context.Context, reader io.Reader, contentType string, options SaveOptions) (*ObjectInfo, error) {
	ctx = ensureContext(ctx)
	if reader == nil {
		return nil, ErrInvalidPath
	}
	if err := disk.ready(); err != nil {
		return nil, err
	}

	objectPath, err := resolveObjectPath(options)
	if err != nil {
		return nil, err
	}

	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = disk.maxUploadSize
	}
	stream, contentType, prefixSize, err := readerWithSniffedContentType(reader, contentType)
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && prefixSize > maxBytes {
		return nil, ErrTooLarge
	}

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)
	go func() {
		err := writeMediaGatewayUpload(writer, disk.library, objectPath, options, stream, maxBytes)
		if err == nil {
			err = writer.Close()
		}
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.Close()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disk.endpoint("/v1/objects/upload"), pr)
	if err != nil {
		_ = pr.Close()
		return nil, err
	}
	req.Header.Set("Authorization", disk.bearer())
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := disk.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, disk.readError(resp)
	}

	var view mediaGatewayObjectView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		return nil, fmt.Errorf("media-gateway: decode upload response: %w", err)
	}
	key := view.Key
	if key == "" {
		key = objectPath
	}
	url := view.GatewayURL
	if url == "" {
		url = disk.URL(key)
	}
	return &ObjectInfo{
		Path:        key,
		URL:         url,
		Size:        view.Size,
		Checksum:    view.SHA256,
		ContentType: contentType,
	}, nil
}

func writeMediaGatewayUpload(writer *multipart.Writer, library, objectPath string, options SaveOptions, stream io.Reader, maxBytes int64) error {
	if err := writer.WriteField("library", library); err != nil {
		return err
	}
	if objectPath != "" {
		if err := writer.WriteField("key", objectPath); err != nil {
			return err
		}
	}
	if options.Overwrite {
		if err := writer.WriteField("overwrite", "true"); err != nil {
			return err
		}
	}
	filename := options.OriginalName
	if filename == "" {
		filename = path.Base(objectPath)
	}
	if filename == "" || filename == "." {
		filename = "file.bin"
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return err
	}
	var dest io.Writer = part
	if maxBytes > 0 {
		dest = &maxBytesWriter{w: part, limit: maxBytes}
	}
	_, err = io.Copy(dest, stream)
	return err
}

type maxBytesWriter struct {
	w     io.Writer
	n     int64
	limit int64
}

func (w *maxBytesWriter) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return w.w.Write(p)
	}
	remain := w.limit - w.n
	if remain <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) <= remain {
		n, err := w.w.Write(p)
		w.n += int64(n)
		return n, err
	}
	n, err := w.w.Write(p[:remain])
	w.n += int64(n)
	if err != nil {
		return n, err
	}
	return n, ErrTooLarge
}

func (disk *MediaGatewayDisk) Delete(ctx context.Context, objectPath string) error {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return err
	}
	resp, err := disk.postJSON(ctx, "/v1/objects/delete", map[string]any{
		"library": disk.library,
		"key":     cleaned,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	err = disk.readError(resp)
	if isMediaGatewayNotFound(resp.StatusCode, err) {
		return nil
	}
	return err
}

func (disk *MediaGatewayDisk) Exists(ctx context.Context, objectPath string) (bool, error) {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return false, err
	}
	resp, err := disk.postJSON(ctx, "/v1/objects/exists", map[string]any{
		"library": disk.library,
		"key":     cleaned,
	})
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err = disk.readError(resp)
		if isMediaGatewayNotFound(resp.StatusCode, err) {
			return false, nil
		}
		return false, err
	}
	var payload struct {
		Exists bool   `json:"exists"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false, fmt.Errorf("media-gateway: decode exists response: %w", err)
	}
	if strings.EqualFold(payload.Status, "deleted") {
		return false, nil
	}
	return payload.Exists, nil
}

func (disk *MediaGatewayDisk) URL(objectPath string, options ...URLOption) string {
	return publicURL(disk.publicBaseURL, objectPath, options...)
}

// mediaGatewayPublicImageExts maps to image/* content types in the gateway;
// libraries configure sign_images as optional, so the public host serves them
// directly. Paths without an extension are directory prefixes (e.g. the
// emotion baseDir), not objects, and never go through get-url.
var mediaGatewayPublicImageExts = map[string]bool{
	"jpg":  true,
	"jpeg": true,
	"png":  true,
	"gif":  true,
	"webp": true,
}

// mediaGatewayNeedsSignedURL reports whether the key must be fetched through
// POST /v1/objects/get-url (sign_files=required).
func mediaGatewayNeedsSignedURL(key string) bool {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(key), "."))
	if ext == "" || mediaGatewayPublicImageExts[ext] {
		return false
	}
	return true
}

type mediaGatewayURLPayload struct {
	Library string `json:"library"`
	Key     string `json:"key"`
	Via     string `json:"via"`
	Suffix  string `json:"suffix,omitempty"`
	SignTTL int    `json:"sign_ttl,omitempty"`
}

// SignedURL returns the public host URL for images and directory prefixes,
// and a gateway-signed URL for other file extensions. Forwards the thumbnail
// suffix and optional signature TTL; fails closed on signing errors
// (PHP MediaGatewayStorageHandler 298bfc8 parity).
func (disk *MediaGatewayDisk) SignedURL(ctx context.Context, objectPath string, options ...URLOption) (string, error) {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return "", err
	}
	if !mediaGatewayNeedsSignedURL(cleaned) {
		return publicURL(disk.publicBaseURL, cleaned, options...), nil
	}
	opts := URLOptions{}
	for _, option := range options {
		option(&opts)
	}
	resp, err := disk.postJSON(ctx, "/v1/objects/get-url", mediaGatewayURLPayload{
		Library: disk.library,
		Key:     cleaned,
		Via:     "gateway",
		Suffix:  opts.Size,
		SignTTL: opts.SignTTL,
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", disk.readError(resp)
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, mediaGatewayMaxErrorBytes)).Decode(&body); err != nil {
		return "", fmt.Errorf("media-gateway: decode get-url response: %w", err)
	}
	if strings.TrimSpace(body.URL) == "" {
		return "", fmt.Errorf("media-gateway: get-url: empty url")
	}
	return body.URL, nil
}

func (disk *MediaGatewayDisk) OpenPath(string) (string, error) {
	return "", ErrUnsupported
}

func (disk *MediaGatewayDisk) ready() error {
	if disk == nil || disk.apiHost == "" || disk.appID == "" || disk.secret == "" || disk.library == "" {
		return fmt.Errorf("media-gateway: api_host, app_id, secret and library are required")
	}
	return nil
}

func (disk *MediaGatewayDisk) bearer() string {
	return "Bearer " + disk.appID + ":" + disk.secret
}

func (disk *MediaGatewayDisk) endpoint(p string) string {
	return disk.apiHost + p
}

func (disk *MediaGatewayDisk) postJSON(ctx context.Context, path string, payload any) (*http.Response, error) {
	if err := disk.ready(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disk.endpoint(path), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", disk.bearer())
	req.Header.Set("Content-Type", "application/json")
	return disk.httpClient.Do(req)
}

func (disk *MediaGatewayDisk) readError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, mediaGatewayMaxErrorBytes))
	msg := strings.TrimSpace(string(body))
	var payload mediaGatewayErrorBody
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		msg = strings.TrimSpace(payload.Error)
	}
	if msg == "" {
		msg = strings.TrimSpace(resp.Status)
	}
	if isMediaGatewayTooLarge(msg) {
		return ErrTooLarge
	}
	return fmt.Errorf("media-gateway: %s", msg)
}

func isMediaGatewayTooLarge(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "too large") || strings.Contains(lower, "file too large")
}

func isMediaGatewayNotFound(status int, err error) bool {
	if status == http.StatusNotFound {
		return true
	}
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "not found")
}
