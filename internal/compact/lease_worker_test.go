package compact

import (
	"context"
	"testing"
	"time"

	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestDistributedLeaseCoordinatorMutualExclusionAndExpiry(t *testing.T) {
	kv := memstore.NewKVStore()
	coord := NewDistributedLeaseCoordinator(kv)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	coord.nowFn = func() time.Time { return now }

	ctx := context.Background()
	ok, err := coord.Acquire(ctx, "worker:consolidation:ns1", "pod-1", 30*time.Second)
	if err != nil || !ok {
		t.Fatalf("pod-1 initial acquire failed: ok=%v err=%v", ok, err)
	}

	// Competing pod cannot steal active lease.
	ok, err = coord.Acquire(ctx, "worker:consolidation:ns1", "pod-2", 30*time.Second)
	if err != nil || ok {
		t.Fatalf("pod-2 should be blocked while pod-1 holds lease: ok=%v err=%v", ok, err)
	}

	// Non-owner release is ignored.
	if err := coord.Release(ctx, "worker:consolidation:ns1", "pod-2"); err != nil {
		t.Fatal(err)
	}
	ok, err = coord.Acquire(ctx, "worker:consolidation:ns1", "pod-2", 30*time.Second)
	if err != nil || ok {
		t.Fatalf("pod-2 should still be blocked after non-owner release: ok=%v err=%v", ok, err)
	}

	// Owner can renew its own lease.
	ok, err = coord.Acquire(ctx, "worker:consolidation:ns1", "pod-1", 30*time.Second)
	if err != nil || !ok {
		t.Fatalf("pod-1 renewal failed: ok=%v err=%v", ok, err)
	}

	// After TTL expiry, pod-2 can take over.
	now = now.Add(31 * time.Second)
	ok, err = coord.Acquire(ctx, "worker:consolidation:ns1", "pod-2", 30*time.Second)
	if err != nil || !ok {
		t.Fatalf("pod-2 takeover after expiry failed: ok=%v err=%v", ok, err)
	}

	// Owner release frees lease immediately for pod-1.
	if err := coord.Release(ctx, "worker:consolidation:ns1", "pod-2"); err != nil {
		t.Fatal(err)
	}
	ok, err = coord.Acquire(ctx, "worker:consolidation:ns1", "pod-1", 30*time.Second)
	if err != nil || !ok {
		t.Fatalf("pod-1 acquire after release failed: ok=%v err=%v", ok, err)
	}
}

func TestPartitionNamespacesCoversEveryNamespaceOnce(t *testing.T) {
	all := []string{"ns-a", "ns-b", "ns-c", "ns-d", "ns-e", "ns-f", "ns-g", "ns-h"}
	seen := make(map[string]int)
	for shard := 0; shard < 3; shard++ {
		part := PartitionNamespaces(all, shard, 3)
		for _, ns := range part {
			seen[ns]++
		}
	}
	if len(seen) != len(all) {
		t.Fatalf("expected all %d namespaces covered, got %d (%v)", len(all), len(seen), seen)
	}
	for ns, count := range seen {
		if count != 1 {
			t.Fatalf("namespace %q assigned %d times, want 1", ns, count)
		}
	}
}
