package trade

import (
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultQueryCacheTTL keeps identical Gear Check queries cached for 4 minutes
	// (within the 3-5 minute spec window) to avoid redundant Official Trade2 calls.
	DefaultQueryCacheTTL = 4 * time.Minute

	// maxQueryCacheEntries bounds in-memory cache size during long play sessions.
	maxQueryCacheEntries = 128
)

// CachedSearchEntry stores a raw Trade2 SearchResult and optional secondary estimate so
// repeated queries within TTL return an instant Listing Summary with up-to-date ages and
// live Display Currency formatting without calling the Trade2 API.
type CachedSearchEntry struct {
	Result            SearchResult
	SecondaryEstimate *SecondaryValuation
	StoredAt          time.Time
}

// QueryCache is a thread-safe TTL cache keyed by normalized Gear Check filter signatures.
type QueryCache struct {
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]CachedSearchEntry
}

// NewQueryCache creates a QueryCache with ttl (defaults to DefaultQueryCacheTTL when <= 0).
func NewQueryCache(ttl time.Duration, now func() time.Time) *QueryCache {
	if ttl <= 0 {
		ttl = DefaultQueryCacheTTL
	}
	if now == nil {
		now = time.Now
	}
	return &QueryCache{
		ttl:     ttl,
		now:     now,
		entries: make(map[string]CachedSearchEntry),
	}
}

// Get returns a non-expired cached entry for key, evicting it lazily if expired.
func (c *QueryCache) Get(key string) (CachedSearchEntry, bool) {
	if key == "" {
		return CachedSearchEntry{}, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if !ok {
		return CachedSearchEntry{}, false
	}
	if c.now().Sub(entry.StoredAt) >= c.ttl {
		delete(c.entries, key)
		return CachedSearchEntry{}, false
	}
	return entry, true
}

// Set stores entry under key, pruning expired entries and evicting the oldest entry if full.
func (c *QueryCache) Set(key string, res SearchResult, secondary *SecondaryValuation) {
	if key == "" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	if len(c.entries) >= maxQueryCacheEntries {
		// First sweep expired entries before evicting the oldest live entry.
		for k, v := range c.entries {
			if now.Sub(v.StoredAt) >= c.ttl {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= maxQueryCacheEntries {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range c.entries {
				if oldestKey == "" || v.StoredAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.StoredAt
				}
			}
			if oldestKey != "" {
				delete(c.entries, oldestKey)
			}
		}
	}

	c.entries[key] = CachedSearchEntry{
		Result:            res,
		SecondaryEstimate: secondary,
		StoredAt:          now,
	}
}

// BuildQueryCacheKey produces a canonical, order-independent cache signature for a Gear Check
// search so identical filters (regardless of modifier check order or whitespace) share one cache entry,
// while also returning any unresolved checked modifiers for accurate per-query warnings.
func BuildQueryCacheKey(league string, input GearSearchInput, meta *MetadataService) (string, []string, error) {
	payload, skippedMods, err := BuildSearchPayload(input, meta, StatusSecurable)
	if err != nil {
		return "", skippedMods, err
	}

	// Sort stat filters deterministically so checking Mod A + Mod B matches Mod B + Mod A.
	if len(payload.Query.Stats) > 0 && len(payload.Query.Stats[0].Filters) > 1 {
		filters := payload.Query.Stats[0].Filters
		sort.Slice(filters, func(i, j int) bool {
			if filters[i].ID != filters[j].ID {
				return filters[i].ID < filters[j].ID
			}
			return boundSortKey(filters[i].Value) < boundSortKey(filters[j].Value)
		})
	}

	keyObj := struct {
		League  string        `json:"league"`
		Payload SearchPayload `json:"payload"`
	}{
		League:  strings.ToLower(strings.TrimSpace(league)),
		Payload: payload,
	}
	encoded, err := json.Marshal(keyObj)
	if err != nil {
		return "", skippedMods, err
	}
	return string(encoded), skippedMods, nil
}

func boundSortKey(b *BoundFilter) string {
	if b == nil {
		return ""
	}
	encoded, _ := json.Marshal(b)
	return string(encoded)
}
