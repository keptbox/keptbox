package preview

import "sync"

// ListingCache keeps the most recent archive listings in memory. Keys hold
// the file's revision, so a changed file is simply a different key. It holds
// so many listings, and no more than maxCached of them all together.
type ListingCache struct {
	mu    sync.Mutex
	size  int
	bytes int
	items map[string]Listing
	order []string
}

const maxCached = 32 << 20

// weight is about what a listing takes in memory.
func (l Listing) weight() int {
	n := 64 * len(l.Entries)
	for _, e := range l.Entries {
		n += len(e.Path)
	}
	return n
}

func newListingCache(size int) *ListingCache {
	return &ListingCache{size: size, items: map[string]Listing{}}
}

func (c *ListingCache) get(key string) (Listing, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.items[key]
	return l, ok
}

func (c *ListingCache) put(key string, l Listing) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.items[key]; ok {
		c.bytes -= old.weight()
	} else {
		c.order = append(c.order, key)
	}
	c.items[key] = l
	c.bytes += l.weight()
	for len(c.order) > 1 && (len(c.order) > c.size || c.bytes > maxCached) {
		oldest := c.order[0]
		c.order = c.order[1:]
		c.bytes -= c.items[oldest].weight()
		delete(c.items, oldest)
	}
}

// Get returns the listing stored under key.
func (c *ListingCache) Get(key string) (Listing, bool) { return c.get(key) }

// Put stores a listing, unless it was cut short by a limit that may not hold
// next time (a deadline): only complete listings, or ones at the entry limit.
func (c *ListingCache) Put(key string, l Listing) {
	if !l.Truncated || len(l.Entries) >= MaxEntries {
		c.put(key, l)
	}
}
