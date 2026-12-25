package market

import (
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	val       V
	expiresAt time.Time
	hasExpiry bool
}

// TTLCache is a generic, thread-safe in-memory cache with per-entry expiration.
type TTLCache[K comparable, V any] struct {
	mu         sync.RWMutex
	defaultTTL time.Duration
	nowFn      func() time.Time
	items      map[K]cacheEntry[V]
}

// NewTTLCache creates a TTLCache with the given default TTL.
// A non-positive defaultTTL means entries written with Set do not expire automatically.
func NewTTLCache[K comparable, V any](defaultTTL time.Duration) *TTLCache[K, V] {
	return &TTLCache[K, V]{
		defaultTTL: defaultTTL,
		nowFn:      time.Now,
		items:      make(map[K]cacheEntry[V]),
	}
}

func (c *TTLCache[K, V]) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

// Get returns the cached value and true if present and not expired.
func (c *TTLCache[K, V]) Get(key K) (V, bool) {
	now := c.now()
	c.mu.RLock()
	entry, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		var zero V
		return zero, false
	}
	if entry.hasExpiry && !now.Before(entry.expiresAt) {
		c.mu.Lock()
		// Re-check under write lock so a concurrent Set is not clobbered.
		if cur, still := c.items[key]; still && cur.hasExpiry && !now.Before(cur.expiresAt) {
			delete(c.items, key)
		}
		c.mu.Unlock()
		var zero V
		return zero, false
	}
	return entry.val, true
}

// Set stores val under key using the cache's default TTL.
func (c *TTLCache[K, V]) Set(key K, val V) {
	c.SetWithTTL(key, val, c.defaultTTL)
}

// SetWithTTL stores val under key with an explicit TTL.
// A non-positive TTL stores the entry without time-based expiration.
func (c *TTLCache[K, V]) SetWithTTL(key K, val V, ttl time.Duration) {
	entry := cacheEntry[V]{val: val}
	if ttl > 0 {
		entry.expiresAt = c.now().Add(ttl)
		entry.hasExpiry = true
	}
	c.mu.Lock()
	c.items[key] = entry
	c.mu.Unlock()
}

// Delete removes key from the cache if present.
func (c *TTLCache[K, V]) Delete(key K) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// Clear removes all entries from the cache.
func (c *TTLCache[K, V]) Clear() {
	c.mu.Lock()
	clear(c.items)
	c.mu.Unlock()
}

// Len returns the number of live (non-expired) entries and prunes expired ones.
func (c *TTLCache[K, V]) Len() int {
	now := c.now()
	c.mu.Lock()
	for k, entry := range c.items {
		if entry.hasExpiry && !now.Before(entry.expiresAt) {
			delete(c.items, k)
		}
	}
	n := len(c.items)
	c.mu.Unlock()
	return n
}

// ashareDailyCache caches A-share daily bars only outside Asia/Shanghai trading hours
// and clears all entries automatically when the Asia/Shanghai calendar date rolls over.
type ashareDailyCache[K comparable, V any] struct {
	mu      sync.RWMutex
	dateStr string
	inner   *TTLCache[K, V]
}

func newAShareDailyCache[K comparable, V any]() *ashareDailyCache[K, V] {
	return &ashareDailyCache[K, V]{
		inner: NewTTLCache[K, V](0),
	}
}

func (c *ashareDailyCache[K, V]) Get(key K, now time.Time) (V, bool) {
	if IsAShareTradingNow(now) {
		var zero V
		return zero, false
	}
	today := now.In(shanghaiLoc).Format("2006-01-02")

	c.mu.RLock()
	curDate := c.dateStr
	c.mu.RUnlock()

	if curDate != today {
		c.mu.Lock()
		if c.dateStr != today {
			c.inner.Clear()
			c.dateStr = today
		}
		c.mu.Unlock()
		var zero V
		return zero, false
	}
	return c.inner.Get(key)
}

func (c *ashareDailyCache[K, V]) Set(key K, val V, now time.Time) {
	if IsAShareTradingNow(now) {
		return
	}
	today := now.In(shanghaiLoc).Format("2006-01-02")

	c.mu.Lock()
	if c.dateStr != today {
		c.inner.Clear()
		c.dateStr = today
	}
	c.inner.SetWithTTL(key, val, 0)
	c.mu.Unlock()
}

func (c *ashareDailyCache[K, V]) Clear() {
	c.mu.Lock()
	c.dateStr = ""
	c.inner.Clear()
	c.mu.Unlock()
}
