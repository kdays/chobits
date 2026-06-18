package security

import (
	"context"
	"sync"
	"time"

	"github.com/kdays/chobits/cache"
)

type NonceCache interface {
	Use(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

type MemoryNonceCache struct {
	mu    sync.Mutex
	items map[string]time.Time
	now   func() time.Time
}

func NewMemoryNonceCache() *MemoryNonceCache {
	return &MemoryNonceCache{
		items: map[string]time.Time{},
		now:   time.Now,
	}
}

func (cache *MemoryNonceCache) Use(_ context.Context, key string, ttl time.Duration) (bool, error) {
	now := cache.now()
	expiresAt := now.Add(ttl)
	cache.mu.Lock()
	defer cache.mu.Unlock()

	for existingKey, existingExpiry := range cache.items {
		if !existingExpiry.After(now) {
			delete(cache.items, existingKey)
		}
	}
	if existingExpiry, ok := cache.items[key]; ok && existingExpiry.After(now) {
		return false, nil
	}
	cache.items[key] = expiresAt
	return true, nil
}

type CacheNonceCache struct {
	Store  cache.Cache
	Prefix string
}

func (cache CacheNonceCache) Use(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if cache.Store == nil {
		return false, nil
	}
	count, err := cache.Store.Increment(ctx, cache.Prefix+key, 1, ttl)
	if err != nil {
		return false, err
	}
	return count == 1, nil
}
