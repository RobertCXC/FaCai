package market

import (
	"container/list"
	"sync"
	"time"
)

type cacheEntry[V any] struct {
	val       V
	expiresAt time.Time
	hasExpiry bool
	elem      *list.Element
}

// TTLCache is a generic, thread-safe in-memory cache with per-entry expiration
// and an optional maximum entry capacity (FIFO eviction after pruning expired entries).
type TTLCache[K comparable, V any] struct {
	mu         sync.RWMutex
	defaultTTL time.Duration
	maxEntries int
	nowFn      func() time.Time
	items      map[K]cacheEntry[V]
	order      *list.List
}

// NewTTLCache creates an unbounded TTLCache with the given default TTL.
// A non-positive defaultTTL means entries written with Set do not expire automatically.
func NewTTLCache[K comparable, V any](defaultTTL time.Duration) *TTLCache[K, V] {
	return NewBoundedTTLCache[K, V](defaultTTL, 0)
}

// NewBoundedTTLCache creates a TTLCache capped at maxEntries (<= 0 means unbounded).
func NewBoundedTTLCache[K comparable, V any](defaultTTL time.Duration, maxEntries int) *TTLCache[K, V] {
	var order *list.List
	if maxEntries > 0 {
		order = list.New()
	}
	return &TTLCache[K, V]{
		defaultTTL: defaultTTL,
		maxEntries: maxEntries,
		nowFn:      time.Now,
		items:      make(map[K]cacheEntry[V]),
		order:      order,
	}
}

func (c *TTLCache[K, V]) now() time.Time {
	if c.nowFn != nil {
		return c.nowFn()
	}
	return time.Now()
}

func (c *TTLCache[K, V]) deleteLocked(key K, entry cacheEntry[V]) {
	delete(c.items, key)
	if c.order != nil && entry.elem != nil {
		c.order.Remove(entry.elem)
	}
}

func (c *TTLCache[K, V]) pruneExpiredLocked(now time.Time) {
	for k, entry := range c.items {
		if entry.hasExpiry && !now.Before(entry.expiresAt) {
			c.deleteLocked(k, entry)
		}
	}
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
			c.deleteLocked(key, cur)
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
	now := c.now()
	entry := cacheEntry[V]{val: val}
	if ttl > 0 {
		entry.expiresAt = now.Add(ttl)
		entry.hasExpiry = true
	}
	c.mu.Lock()
	if cur, exists := c.items[key]; exists {
		if c.order != nil && cur.elem != nil {
			c.order.MoveToBack(cur.elem)
			entry.elem = cur.elem
		}
		c.items[key] = entry
		c.mu.Unlock()
		return
	}
	if c.maxEntries > 0 && len(c.items) >= c.maxEntries {
		c.pruneExpiredLocked(now)
		for len(c.items) >= c.maxEntries && c.order != nil && c.order.Len() > 0 {
			front := c.order.Front()
			oldKey := front.Value.(K)
			c.order.Remove(front)
			delete(c.items, oldKey)
		}
	}
	if c.order != nil {
		entry.elem = c.order.PushBack(key)
	}
	c.items[key] = entry
	c.mu.Unlock()
}

// Delete removes key from the cache if present.
func (c *TTLCache[K, V]) Delete(key K) {
	c.mu.Lock()
	if entry, ok := c.items[key]; ok {
		c.deleteLocked(key, entry)
	}
	c.mu.Unlock()
}

// Clear removes all entries from the cache.
func (c *TTLCache[K, V]) Clear() {
	c.mu.Lock()
	clear(c.items)
	if c.order != nil {
		c.order.Init()
	}
	c.mu.Unlock()
}

// Len returns the number of live (non-expired) entries and prunes expired ones.
func (c *TTLCache[K, V]) Len() int {
	now := c.now()
	c.mu.Lock()
	c.pruneExpiredLocked(now)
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
