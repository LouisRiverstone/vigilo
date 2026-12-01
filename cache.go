package vigilo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Cache is the atomic key/value store behind WithoutOverlapping, OnOneServer, pause and
// interrupt. A ttl of 0 never expires.
//
// Its method set is a subset of perago's Cache, so perago's database and Redis caches satisfy it
// as they are. NewMemoryCache is enough for a single process; OnOneServer needs a cache shared by
// every server.
type Cache interface {
	Get(ctx context.Context, key string) (value string, ok bool, err error)
	Put(ctx context.Context, key, value string, ttl time.Duration) error
	// Add stores value only when key is absent or expired, atomically, and reports whether it did.
	Add(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	Forget(ctx context.Context, key string) error
	// ForgetIf deletes key only while it holds value (releasing a lock its owner holds).
	ForgetIf(ctx context.Context, key, value string) (bool, error)
}

type memoryEntry struct {
	value   string
	expires time.Time
}

// MemoryCache is a Cache for a single process (tests, local development).
type MemoryCache struct {
	mu   sync.Mutex
	data map[string]memoryEntry
	now  func() time.Time
}

// NewMemoryCache returns an empty in-process cache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{data: map[string]memoryEntry{}, now: time.Now}
}

// SetClock replaces the cache's clock (tests).
func (c *MemoryCache) SetClock(now func() time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

func (c *MemoryCache) live(key string) (memoryEntry, bool) {
	e, ok := c.data[key]
	if !ok {
		return memoryEntry{}, false
	}
	if !e.expires.IsZero() && !c.now().Before(e.expires) {
		delete(c.data, key)
		return memoryEntry{}, false
	}
	return e, true
}

func (c *MemoryCache) expiry(ttl time.Duration) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return c.now().Add(ttl)
}

func (c *MemoryCache) Get(_ context.Context, key string) (string, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.live(key)
	return e.value, ok, nil
}

func (c *MemoryCache) Put(_ context.Context, key, value string, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[key] = memoryEntry{value: value, expires: c.expiry(ttl)}
	return nil
}

func (c *MemoryCache) Add(_ context.Context, key, value string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.live(key); ok {
		return false, nil
	}
	c.data[key] = memoryEntry{value: value, expires: c.expiry(ttl)}
	return true, nil
}

func (c *MemoryCache) Forget(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.data, key)
	return nil
}

func (c *MemoryCache) ForgetIf(_ context.Context, key, value string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.live(key)
	if !ok || e.value != value {
		return false, nil
	}
	delete(c.data, key)
	return true, nil
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
