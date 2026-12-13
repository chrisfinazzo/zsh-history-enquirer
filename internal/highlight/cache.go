package highlight

import (
	"container/list"
	"sync"

	"github.com/alecthomas/chroma/v2"
)

const defaultCacheCapacity = 512

type cacheEntry struct {
	key    string
	tokens []chroma.Token
}

// tokenCache is a bounded concurrency-safe LRU cache mapping display text to
// immutable Chroma token slices.
type tokenCache struct {
	mu       sync.Mutex
	capacity int
	entries  map[string]*list.Element
	order    *list.List
}

func newTokenCache(capacity int) *tokenCache {
	if capacity <= 0 {
		capacity = defaultCacheCapacity
	}
	return &tokenCache{
		capacity: capacity,
		entries:  make(map[string]*list.Element, capacity),
		order:    list.New(),
	}
}

func (c *tokenCache) get(key string) ([]chroma.Token, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(*cacheEntry)
	if !ok {
		return nil, false
	}
	return entry.tokens, true
}

func (c *tokenCache) put(key string, tokens []chroma.Token) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		if entry, ok := elem.Value.(*cacheEntry); ok {
			entry.tokens = tokens
		}
		c.order.MoveToFront(elem)
		return
	}

	if c.order.Len() >= c.capacity {
		if oldest := c.order.Back(); oldest != nil {
			c.order.Remove(oldest)
			if entry, ok := oldest.Value.(*cacheEntry); ok {
				delete(c.entries, entry.key)
			}
		}
	}

	elem := c.order.PushFront(&cacheEntry{
		key:    key,
		tokens: tokens,
	})
	c.entries[key] = elem
}
