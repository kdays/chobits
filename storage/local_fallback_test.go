package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func testFallbackDisk(t *testing.T) *LocalFallbackDisk {
	t.Helper()
	root := t.TempDir()
	return NewLocalFallbackDisk(DiskConfig{
		Backend:       "local-fallback",
		RootDir:       root,
		PublicBaseURL: "/uploads/attachment/",
		LocalFallback: LocalFallbackConfig{
			PublicBaseURL: "https://cdn.example.test/",
			IndexFile:     filepath.Join(t.TempDir(), "index.json"),
		},
	}, 1024*1024)
}

func TestLocalFallbackDisk(t *testing.T) {
	disk := testFallbackDisk(t)
	ctx := context.Background()
	if got := disk.URL("cover/example.jpg", WithSize("i")); got != "https://cdn.example.test/cover/example.jpg!i" {
		t.Fatalf("fallback URL = %q", got)
	}
	info, err := disk.SaveBytes(ctx, []byte("local image"), "image/jpeg", SaveOptions{Filename: "cover/example.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if info.URL != "/uploads/attachment/cover/example.jpg" {
		t.Fatalf("local URL = %q", info.URL)
	}
	if got := disk.URL("cover/example.jpg", WithSize("i")); got != "/uploads/attachment/cover/example.jpg" {
		t.Fatalf("stored local URL = %q", got)
	}
	data, err := disk.Get(ctx, "cover/example.jpg")
	if err != nil || string(data) != "local image" {
		t.Fatalf("Get = %q, %v", data, err)
	}
	if _, err := disk.OpenPath("cover/example.jpg"); err != nil {
		t.Fatal(err)
	}

	reloaded := testFallbackDisk(t)
	reloaded.local.rootDir = disk.local.rootDir
	reloaded.fallback = disk.fallback
	reloaded.index = newLocalFallbackIndex(disk.index.path, disk.local.rootDir)
	if got := reloaded.URL("cover/example.jpg"); got != "/uploads/attachment/cover/example.jpg" {
		t.Fatalf("reloaded URL = %q", got)
	}
	if err := os.Remove(filepath.Join(disk.local.rootDir, "cover", "example.jpg")); err != nil {
		t.Fatal(err)
	}
	reloaded.index = newLocalFallbackIndex(disk.index.path, disk.local.rootDir)
	if got := reloaded.URL("cover/example.jpg"); got != "https://cdn.example.test/cover/example.jpg" {
		t.Fatalf("reconciled URL = %q", got)
	}
	if err := disk.Delete(ctx, "cover/example.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := disk.Exists(ctx, "cover/example.jpg"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("remote Exists error = %v", err)
	}
}

func TestLocalFallbackDiskIndexFailureRestoresState(t *testing.T) {
	disk := testFallbackDisk(t)
	ctx := context.Background()
	if _, err := disk.SaveBytes(ctx, []byte("original"), "image/jpeg", SaveOptions{Filename: "cover/example.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(disk.index.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(disk.index.path, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := disk.Put(ctx, "cover/example.jpg", []byte("updated")); err == nil {
		t.Fatal("expected overwrite index error")
	}
	data, err := disk.local.Get(ctx, "cover/example.jpg")
	if err != nil || string(data) != "updated" {
		t.Fatalf("overwritten local object = %q, %v", data, err)
	}
	if got := disk.URL("cover/example.jpg"); got != "/uploads/attachment/cover/example.jpg" {
		t.Fatalf("overwrite URL = %q", got)
	}

	if err := disk.Put(ctx, "cover/new.jpg", []byte("new")); err == nil {
		t.Fatal("expected new object index error")
	}
	exists, err := disk.local.Exists(ctx, "cover/new.jpg")
	if err != nil || exists {
		t.Fatalf("new local object exists = %v, %v", exists, err)
	}
	if got := disk.URL("cover/new.jpg"); got != "https://cdn.example.test/cover/new.jpg" {
		t.Fatalf("new object URL = %q", got)
	}
}

func TestLocalFallbackIndexLoadPreservesEntriesOnStatErrors(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.json")
	contents := []byte(`{"files":{"cover/example.jpg":{"size":1,"updated_at":"2026-01-01T00:00:00Z"}}}`)
	if err := os.WriteFile(indexPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "root")
	if err := os.WriteFile(root, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}

	index := newLocalFallbackIndex(indexPath, root)
	if index.loadErr == nil {
		t.Fatal("expected stat error")
	}
	if !index.has("cover/example.jpg") {
		t.Fatal("stat error discarded an indexed object")
	}
	got, err := os.ReadFile(indexPath)
	if err != nil || string(got) != string(contents) {
		t.Fatalf("index was rewritten: %q, %v", got, err)
	}
}

func TestLocalFallbackDiskConcurrentWrites(t *testing.T) {
	disk := testFallbackDisk(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := fmt.Sprintf("cover/%d.jpg", i)
			if _, err := disk.SaveBytes(context.Background(), []byte{byte(i)}, "image/jpeg", SaveOptions{Filename: path}); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	for i := 0; i < 20; i++ {
		path := fmt.Sprintf("cover/%d.jpg", i)
		if got := disk.URL(path); got != "/uploads/attachment/"+path {
			t.Fatalf("URL(%q) = %q", path, got)
		}
	}
}

func TestManagerWiresLocalFallback(t *testing.T) {
	manager := NewManager(Config{Disks: map[string]DiskConfig{
		"attachment": {
			Backend:       "local-fallback",
			RootDir:       t.TempDir(),
			PublicBaseURL: "/uploads/",
			LocalFallback: LocalFallbackConfig{PublicBaseURL: "https://cdn.example.test/"},
		},
	}})
	if _, ok := manager.Disk("attachment").(*LocalFallbackDisk); !ok {
		t.Fatalf("disk type = %T", manager.Disk("attachment"))
	}
}
