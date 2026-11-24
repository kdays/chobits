package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type localFallbackEntry struct {
	Size        int64     `json:"size"`
	ContentType string    `json:"content_type,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type localFallbackIndex struct {
	mu      sync.RWMutex
	path    string
	files   map[string]localFallbackEntry
	loadErr error
}

func newLocalFallbackIndex(path, rootDir string) *localFallbackIndex {
	if strings.TrimSpace(path) == "" {
		path = rootDir + ".local-fallback.json"
	}
	index := &localFallbackIndex{path: path, files: map[string]localFallbackEntry{}}
	index.load(rootDir)
	return index
}

func (index *localFallbackIndex) load(rootDir string) {
	index.mu.Lock()
	defer index.mu.Unlock()
	data, err := os.ReadFile(index.path)
	if err != nil && !os.IsNotExist(err) {
		index.loadErr = err
		return
	}
	if len(data) > 0 {
		var stored struct {
			Files map[string]localFallbackEntry `json:"files"`
		}
		if err := json.Unmarshal(data, &stored); err != nil {
			index.loadErr = fmt.Errorf("load local fallback index: %w", err)
			return
		}
		if stored.Files != nil {
			index.files = stored.Files
		}
	}
	changed := false
	for path := range index.files {
		if _, err := os.Stat(filepath.Join(rootDir, filepath.FromSlash(path))); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				index.loadErr = fmt.Errorf("check local fallback object %q: %w", path, err)
				return
			}
			delete(index.files, path)
			changed = true
		}
	}
	if changed {
		index.loadErr = index.saveLocked()
	}
}

func (index *localFallbackIndex) has(path string) bool {
	index.mu.RLock()
	defer index.mu.RUnlock()
	_, ok := index.files[path]
	return ok
}

func (index *localFallbackIndex) put(path string, info *ObjectInfo) error {
	index.mu.Lock()
	defer index.mu.Unlock()
	if index.loadErr != nil {
		return index.loadErr
	}
	entry := localFallbackEntry{UpdatedAt: time.Now().UTC()}
	if info != nil {
		entry.Size = info.Size
		entry.ContentType = info.ContentType
	}
	previous, existed := index.files[path]
	index.files[path] = entry
	if err := index.saveLocked(); err != nil {
		if existed {
			index.files[path] = previous
		} else {
			delete(index.files, path)
		}
		return err
	}
	return nil
}

func (index *localFallbackIndex) delete(path string) error {
	index.mu.Lock()
	defer index.mu.Unlock()
	if index.loadErr != nil {
		return index.loadErr
	}
	delete(index.files, path)
	return index.saveLocked()
}

func (index *localFallbackIndex) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(index.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Files map[string]localFallbackEntry `json:"files"`
	}{Files: index.files}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	file, err := os.CreateTemp(filepath.Dir(index.path), ".local-fallback-*")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temporary, index.path)
}

type LocalFallbackDisk struct {
	local    *LocalDisk
	fallback *ExternalDisk
	index    *localFallbackIndex
}

func NewLocalFallbackDisk(cfg DiskConfig, maxUploadSize int64) *LocalFallbackDisk {
	fallbackCfg := cfg
	fallbackCfg.PublicBaseURL = cfg.LocalFallback.PublicBaseURL
	return &LocalFallbackDisk{
		local:    NewLocalDisk(cfg, maxUploadSize),
		fallback: NewExternalDisk(fallbackCfg),
		index:    newLocalFallbackIndex(cfg.LocalFallback.IndexFile, cfg.RootDir),
	}
}

func (disk *LocalFallbackDisk) hasLocal(objectPath string) (string, bool) {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return "", false
	}
	return cleaned, disk.index.has(cleaned)
}

func (disk *LocalFallbackDisk) Get(ctx context.Context, objectPath string) ([]byte, error) {
	cleaned, local := disk.hasLocal(objectPath)
	if local {
		return disk.local.Get(ctx, cleaned)
	}
	return disk.fallback.Get(ctx, objectPath)
}

func (disk *LocalFallbackDisk) Put(ctx context.Context, objectPath string, data []byte) error {
	_, err := disk.SaveBytes(ctx, data, "", SaveOptions{Filename: objectPath, Overwrite: true})
	return err
}

func (disk *LocalFallbackDisk) SaveUpload(ctx context.Context, file *multipart.FileHeader, options SaveOptions) (*ObjectInfo, error) {
	info, err := disk.local.SaveUpload(ctx, file, options)
	return disk.record(info, err)
}

func (disk *LocalFallbackDisk) SaveStream(ctx context.Context, reader io.Reader, contentType string, options SaveOptions) (*ObjectInfo, error) {
	info, err := disk.local.SaveStream(ctx, reader, contentType, options)
	return disk.record(info, err)
}

func (disk *LocalFallbackDisk) SaveBytes(ctx context.Context, data []byte, contentType string, options SaveOptions) (*ObjectInfo, error) {
	info, err := disk.local.SaveBytes(ctx, data, contentType, options)
	return disk.record(info, err)
}

func (disk *LocalFallbackDisk) record(info *ObjectInfo, saveErr error) (*ObjectInfo, error) {
	if saveErr != nil {
		return nil, saveErr
	}
	if err := disk.index.put(info.Path, info); err != nil {
		if !disk.index.has(info.Path) {
			_ = disk.local.Delete(context.Background(), info.Path)
		}
		return nil, err
	}
	return info, nil
}

func (disk *LocalFallbackDisk) Delete(ctx context.Context, objectPath string) error {
	cleaned, err := cleanObjectPath(objectPath)
	if err != nil {
		return err
	}
	if err := disk.local.Delete(ctx, cleaned); err != nil {
		return err
	}
	return disk.index.delete(cleaned)
}

func (disk *LocalFallbackDisk) Exists(ctx context.Context, objectPath string) (bool, error) {
	cleaned, local := disk.hasLocal(objectPath)
	if local {
		return disk.local.Exists(ctx, cleaned)
	}
	return disk.fallback.Exists(ctx, objectPath)
}

func (disk *LocalFallbackDisk) URL(objectPath string, options ...URLOption) string {
	cleaned, local := disk.hasLocal(objectPath)
	if local {
		return disk.local.URL(cleaned)
	}
	return disk.fallback.URL(objectPath, options...)
}

func (disk *LocalFallbackDisk) OpenPath(objectPath string) (string, error) {
	cleaned, local := disk.hasLocal(objectPath)
	if local {
		return disk.local.OpenPath(cleaned)
	}
	return disk.fallback.OpenPath(objectPath)
}
