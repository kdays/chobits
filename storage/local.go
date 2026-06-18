package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
)

type LocalDisk struct {
	rootDir       string
	publicBaseURL string
	maxUploadSize int64
	dirMode       os.FileMode
	fileMode      os.FileMode
}

func NewLocalDisk(cfg DiskConfig, maxUploadSize int64) *LocalDisk {
	dirMode := os.FileMode(cfg.Local.CreateDirMode)
	if dirMode == 0 {
		dirMode = 0o755
	}
	fileMode := os.FileMode(cfg.Local.FileMode)
	if fileMode == 0 {
		fileMode = 0o644
	}
	return &LocalDisk{
		rootDir:       cfg.RootDir,
		publicBaseURL: cfg.PublicBaseURL,
		maxUploadSize: maxUploadSize,
		dirMode:       dirMode,
		fileMode:      fileMode,
	}
}

func (disk *LocalDisk) Get(ctx context.Context, objectPath string) ([]byte, error) {
	ctx = ensureContext(ctx)
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(disk.rootDir, filepath.FromSlash(cleaned)))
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

func (disk *LocalDisk) Put(ctx context.Context, objectPath string, data []byte) error {
	_, err := disk.SaveBytes(ctx, data, "", SaveOptions{
		Filename:  objectPath,
		Overwrite: true,
	})
	return err
}

func (disk *LocalDisk) SaveUpload(ctx context.Context, fileHeader *multipart.FileHeader, options SaveOptions) (*ObjectInfo, error) {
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

func (disk *LocalDisk) SaveBytes(ctx context.Context, data []byte, contentType string, options SaveOptions) (*ObjectInfo, error) {
	return disk.SaveStream(ctx, bytes.NewReader(data), contentType, options)
}

func (disk *LocalDisk) SaveStream(ctx context.Context, reader io.Reader, contentType string, options SaveOptions) (*ObjectInfo, error) {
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

	targetPath := filepath.Join(disk.rootDir, filepath.FromSlash(objectPath))
	if err := os.MkdirAll(filepath.Dir(targetPath), disk.dirMode); err != nil {
		return nil, err
	}

	flags := os.O_CREATE | os.O_WRONLY
	if options.Overwrite {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}

	target, err := os.OpenFile(targetPath, flags, disk.fileMode)
	if err != nil {
		return nil, err
	}
	defer target.Close()

	stream, contentType, _, err := readerWithSniffedContentType(reader, contentType)
	if err != nil {
		_ = os.Remove(targetPath)
		return nil, err
	}
	if maxBytes > 0 {
		stream = io.LimitReader(stream, maxBytes+1)
	}

	hasher := sha256.New()
	writer := io.MultiWriter(target, hasher)
	size, err := io.Copy(writer, stream)
	if err != nil {
		_ = os.Remove(targetPath)
		return nil, err
	}
	if maxBytes > 0 && size > maxBytes {
		_ = os.Remove(targetPath)
		return nil, ErrTooLarge
	}

	select {
	case <-ctx.Done():
		_ = os.Remove(targetPath)
		return nil, ctx.Err()
	default:
	}

	return &ObjectInfo{
		Path:        objectPath,
		URL:         disk.URL(objectPath),
		Size:        size,
		Checksum:    hex.EncodeToString(hasher.Sum(nil)),
		ContentType: contentType,
	}, nil
}

func (disk *LocalDisk) Delete(_ context.Context, objectPath string) error {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(disk.rootDir, filepath.FromSlash(cleaned)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (disk *LocalDisk) Exists(_ context.Context, objectPath string) (bool, error) {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(filepath.Join(disk.rootDir, filepath.FromSlash(cleaned)))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (disk *LocalDisk) URL(objectPath string, _ ...URLOption) string {
	return publicURL(disk.publicBaseURL, objectPath)
}

func (disk *LocalDisk) OpenPath(objectPath string) (string, error) {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return "", err
	}
	return filepath.Join(disk.rootDir, filepath.FromSlash(cleaned)), nil
}
