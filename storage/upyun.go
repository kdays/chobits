//go:build upyun

package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime/multipart"
	"strings"

	"github.com/upyun/go-sdk/v3/upyun"
)

type UpYunDisk struct {
	client        *upyun.UpYun
	publicBaseURL string
	maxUploadSize int64
}

func NewUpYunDisk(cfg DiskConfig, maxUploadSize int64) *UpYunDisk {
	return &UpYunDisk{
		client: upyun.NewUpYun(&upyun.UpYunConfig{
			Bucket:   cfg.UpYun.Bucket,
			Operator: cfg.UpYun.Operator,
			Password: cfg.UpYun.Password,
			UseHTTP:  cfg.UpYun.UseHTTP,
		}),
		publicBaseURL: cfg.PublicBaseURL,
		maxUploadSize: maxUploadSize,
	}
}

func (disk *UpYunDisk) Get(ctx context.Context, objectPath string) ([]byte, error) {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	var buf bytes.Buffer
	_, err = disk.client.Get(&upyun.GetObjectConfig{
		Path:   "/" + strings.TrimPrefix(cleaned, "/"),
		Writer: &buf,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (disk *UpYunDisk) Put(ctx context.Context, objectPath string, data []byte) error {
	_, err := disk.SaveBytes(ctx, data, "", SaveOptions{
		Filename:  objectPath,
		Overwrite: true,
	})
	return err
}

func (disk *UpYunDisk) SaveUpload(ctx context.Context, fileHeader *multipart.FileHeader, options SaveOptions) (*ObjectInfo, error) {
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

func (disk *UpYunDisk) SaveBytes(ctx context.Context, data []byte, contentType string, options SaveOptions) (*ObjectInfo, error) {
	return disk.SaveStream(ctx, bytes.NewReader(data), contentType, options)
}

func (disk *UpYunDisk) SaveStream(ctx context.Context, reader io.Reader, contentType string, options SaveOptions) (*ObjectInfo, error) {
	ctx = ensureContext(ctx)
	if reader == nil {
		return nil, ErrInvalidPath
	}
	maxBytes := options.MaxBytes
	if maxBytes <= 0 {
		maxBytes = disk.maxUploadSize
	}

	objectPath, err := resolveObjectPath(options)
	if err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	stream, contentType, prefixSize, err := readerWithSniffedContentType(reader, contentType)
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && prefixSize > maxBytes {
		return nil, ErrTooLarge
	}
	if maxBytes > 0 {
		stream = io.LimitReader(stream, maxBytes+1)
	}

	hasher := sha256.New()
	counter := &countingReader{reader: io.TeeReader(stream, hasher)}
	headers := map[string]string{"Content-Type": contentType}
	if err := disk.client.Put(&upyun.PutObjectConfig{
		Path:    "/" + strings.TrimPrefix(objectPath, "/"),
		Reader:  counter,
		Headers: headers,
	}); err != nil {
		return nil, err
	}
	if maxBytes > 0 && counter.n > maxBytes {
		_ = disk.Delete(context.Background(), objectPath)
		return nil, ErrTooLarge
	}

	select {
	case <-ctx.Done():
		_ = disk.Delete(context.Background(), objectPath)
		return nil, ctx.Err()
	default:
	}

	return &ObjectInfo{
		Path:        objectPath,
		URL:         disk.URL(objectPath),
		Size:        counter.n,
		Checksum:    hex.EncodeToString(hasher.Sum(nil)),
		ContentType: contentType,
	}, nil
}

func (disk *UpYunDisk) Delete(ctx context.Context, objectPath string) error {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	err = disk.client.Delete(&upyun.DeleteObjectConfig{Path: "/" + strings.TrimPrefix(cleaned, "/")})
	if upyun.IsNotExist(err) {
		return nil
	}
	return err
}

func (disk *UpYunDisk) Exists(ctx context.Context, objectPath string) (bool, error) {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return false, err
	}
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	default:
	}
	_, err = disk.client.GetInfo("/" + strings.TrimPrefix(cleaned, "/"))
	if err == nil {
		return true, nil
	}
	if upyun.IsNotExist(err) || strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "file not exists") {
		return false, nil
	}
	return false, err
}

func (disk *UpYunDisk) URL(objectPath string, options ...URLOption) string {
	return publicURL(disk.publicBaseURL, objectPath, options...)
}

func (disk *UpYunDisk) OpenPath(string) (string, error) {
	return "", ErrUnsupported
}
