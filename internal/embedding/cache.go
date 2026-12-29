package embedding

import (
	"container/list"
	"context"
	"crypto/sha256"
	"fmt"
	"sync"
)

type cacheEntry struct {
	key [32]byte
	vec []float32
}

// Cached wraps an Embedder with a true LRU cache that avoids re-embedding
// identical text. Thread-safe.
type Cached struct {
	inner    Embedder
	mu       sync.Mutex
	items    map[[32]byte]*list.Element
	lru      *list.List
	maxItems int
}

// NewCached wraps inner with an LRU cache of up to maxItems entries.
func NewCached(inner Embedder, maxItems int) *Cached {
	if maxItems <= 0 {
		maxItems = 4096
	}
	return &Cached{
		inner:    inner,
		items:    make(map[[32]byte]*list.Element, maxItems),
		lru:      list.New(),
		maxItems: maxItems,
	}
}

func (c *Cached) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}

	results := make([][]float32, len(texts))
	var uncached []string
	var uncachedIdx []int

	c.mu.Lock()
	for i, t := range texts {
		key := sha256.Sum256([]byte(t))
		if elem, ok := c.items[key]; ok {
			c.lru.MoveToFront(elem)
			results[i] = elem.Value.(*cacheEntry).vec
		} else {
			uncached = append(uncached, t)
			uncachedIdx = append(uncachedIdx, i)
		}
	}
	c.mu.Unlock()

	if len(uncached) == 0 {
		return results, nil
	}

	vecs, err := c.inner.Embed(ctx, uncached)
	if err != nil {
		return nil, err
	}
	if len(vecs) != len(uncached) {
		return nil, fmt.Errorf("embedder returned %d vectors for %d inputs", len(vecs), len(uncached))
	}

	c.mu.Lock()
	for j, vec := range vecs {
		results[uncachedIdx[j]] = vec
		key := sha256.Sum256([]byte(uncached[j]))
		if elem, ok := c.items[key]; ok {
			elem.Value.(*cacheEntry).vec = vec
			c.lru.MoveToFront(elem)
			continue
		}
		if c.lru.Len() >= c.maxItems {
			if oldest := c.lru.Back(); oldest != nil {
				c.lru.Remove(oldest)
				delete(c.items, oldest.Value.(*cacheEntry).key)
			}
		}
		elem := c.lru.PushFront(&cacheEntry{key: key, vec: vec})
		c.items[key] = elem
	}
	c.mu.Unlock()

	return results, nil
}

func (c *Cached) Dimensions() int {
	return c.inner.Dimensions()
}
