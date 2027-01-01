package compact

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/store"
)

const distributedLeasePrefix = "contextdb:worker_lease:"

type leaseRecord struct {
	OwnerID   string    `json:"owner_id"`
	ExpiresAt time.Time `json:"expires_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// DistributedLeaseCoordinator coordinates exclusive background worker execution
// across horizontally scaled replicas using TTL leases stored in KVStore.
type DistributedLeaseCoordinator struct {
	kv    store.KVStore
	mu    sync.Mutex
	nowFn func() time.Time
}

// NewDistributedLeaseCoordinator constructs a KV-backed worker lease coordinator.
func NewDistributedLeaseCoordinator(kv store.KVStore) *DistributedLeaseCoordinator {
	return &DistributedLeaseCoordinator{
		kv:    kv,
		nowFn: time.Now,
	}
}

// Acquire claims or renews a lease for key on behalf of ownerID for ttl.
// Returns (false, nil) when another live owner holds the lease.
func (c *DistributedLeaseCoordinator) Acquire(ctx context.Context, key, ownerID string, ttl time.Duration) (bool, error) {
	if c == nil || c.kv == nil {
		return true, nil
	}
	key = strings.TrimSpace(key)
	ownerID = strings.TrimSpace(ownerID)
	if key == "" || ownerID == "" {
		return false, fmt.Errorf("lease key and owner_id are required")
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowFn().UTC()
	fullKey := distributedLeasePrefix + key
	if raw, err := c.kv.Get(ctx, fullKey); err == nil && len(raw) > 0 {
		var existing leaseRecord
		if json.Unmarshal(raw, &existing) == nil {
			if existing.OwnerID != ownerID && existing.ExpiresAt.After(now) {
				return false, nil
			}
		}
	}

	rec := leaseRecord{
		OwnerID:   ownerID,
		ExpiresAt: now.Add(ttl),
		UpdatedAt: now,
	}
	encoded, err := json.Marshal(rec)
	if err != nil {
		return false, err
	}
	ttlSec := int(ttl.Seconds())
	if ttlSec < 1 {
		ttlSec = 1
	}
	if err := c.kv.Set(ctx, fullKey, encoded, ttlSec); err != nil {
		return false, err
	}
	return true, nil
}

// Release frees key if and only if ownerID currently owns the lease.
func (c *DistributedLeaseCoordinator) Release(ctx context.Context, key, ownerID string) error {
	if c == nil || c.kv == nil {
		return nil
	}
	key = strings.TrimSpace(key)
	ownerID = strings.TrimSpace(ownerID)
	if key == "" || ownerID == "" {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	fullKey := distributedLeasePrefix + key
	raw, err := c.kv.Get(ctx, fullKey)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var existing leaseRecord
	if json.Unmarshal(raw, &existing) == nil && existing.OwnerID != ownerID {
		return nil
	}
	return c.kv.Delete(ctx, fullKey)
}

// PartitionNamespaces deterministically assigns each namespace to exactly one
// shard in [0, totalShards) using FNV-1a hashing so scaled replicas split
// background maintenance without static manual assignment.
func PartitionNamespaces(namespaces []string, shardIndex, totalShards int) []string {
	if totalShards <= 1 || shardIndex < 0 || shardIndex >= totalShards {
		out := make([]string, len(namespaces))
		copy(out, namespaces)
		return out
	}
	out := make([]string, 0, len(namespaces))
	for _, ns := range namespaces {
		h := fnv.New32a()
		_, _ = h.Write([]byte(ns))
		if int(h.Sum32()%uint32(totalShards)) == shardIndex {
			out = append(out, ns)
		}
	}
	return out
}
