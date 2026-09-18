package apppolicy

import (
	"context"
	"sync"
	"time"
)

type Fetcher func(ctx context.Context) (*Snapshot, error)

// DefaultCacheTTL is how long a first-party service keeps the UC
// resource-policy snapshot. Grant changes invalidate via webhook.
const DefaultCacheTTL = 12 * time.Hour

// CachedSource keeps a snapshot in process memory. The hot path never
// calls Fetch unless the cache is empty or TTL elapsed.
type CachedSource struct {
	TTL    time.Duration
	Fetch  Fetcher
	mu     sync.Mutex
	snap   *Snapshot
	expire time.Time
}

func (c *CachedSource) Snapshot(ctx context.Context) (*Snapshot, error) {
	if c == nil {
		return nil, ErrUnknownKey
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snap != nil && now.Before(c.expire) {
		return c.snap, nil
	}
	if c.Fetch == nil {
		return c.snap, nil
	}
	snap, err := c.Fetch(ctx)
	if err != nil {
		if c.snap != nil {
			return c.snap, nil
		}
		return nil, err
	}
	if snap != nil {
		snap.Index()
	}
	c.snap = snap
	ttl := c.TTL
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	c.expire = now.Add(ttl)
	return c.snap, nil
}

func (c *CachedSource) Lookup(ctx context.Context, key string) (*Entry, error) {
	snap, err := c.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return snap.Lookup(key), nil
}

func (c *CachedSource) Invalidate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.expire = time.Time{}
	c.mu.Unlock()
}

// Refresh drops the TTL and fetches a new snapshot.
func (c *CachedSource) Refresh(ctx context.Context) (*Snapshot, error) {
	c.Invalidate()
	return c.Snapshot(ctx)
}

// CachedSnapshot returns the in-memory snapshot without fetching.
func (c *CachedSource) CachedSnapshot() *Snapshot {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}
