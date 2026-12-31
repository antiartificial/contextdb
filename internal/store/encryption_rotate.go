package store

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"strconv"
	"time"
)

// DEKRotationReport summarizes an online tenant DEK rotation and re-encryption run.
type DEKRotationReport struct {
	Tenant          string    `json:"tenant"`
	PreviousVersion int       `json:"previous_version"`
	NewVersion      int       `json:"new_version"`
	KeyID           string    `json:"key_id"`
	Reencrypted     int       `json:"reencrypted_nodes"`
	Namespaces      []string  `json:"namespaces,omitempty"`
	RotatedAt       time.Time `json:"rotated_at"`
}

func dekVersionKVKey(tenant string, version int) string {
	if version <= 1 {
		return dekKVPrefix + tenant
	}
	return fmt.Sprintf("%s%s:v%d", dekKVPrefix, tenant, version)
}

func dekActiveVersionKVKey(tenant string) string {
	return dekKVPrefix + tenant + ":active_version"
}

func dekCacheKey(tenant string, version int) string {
	return fmt.Sprintf("%s:v%d", tenant, version)
}

func (e *EncryptedGraphStore) activeDEKVersion(ctx context.Context, tenant string) int {
	e.mu.RLock()
	if v, ok := e.activeVer[tenant]; ok && v > 0 {
		e.mu.RUnlock()
		return v
	}
	e.mu.RUnlock()

	if e.kv != nil {
		if raw, err := e.kv.Get(ctx, dekActiveVersionKVKey(tenant)); err == nil && len(raw) > 0 {
			if v, err := strconv.Atoi(string(raw)); err == nil && v > 0 {
				e.mu.Lock()
				e.activeVer[tenant] = v
				e.mu.Unlock()
				return v
			}
		}
	}
	return 1
}

func (e *EncryptedGraphStore) tenantDEKVersion(ctx context.Context, tenant string, version int) ([]byte, error) {
	if version <= 0 {
		version = 1
	}
	ck := dekCacheKey(tenant, version)
	e.mu.RLock()
	if dek, ok := e.deks[ck]; ok {
		e.mu.RUnlock()
		return dek, nil
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if dek, ok := e.deks[ck]; ok {
		return dek, nil
	}

	kvKey := dekVersionKVKey(tenant, version)
	if e.kv != nil {
		if wrapped, err := e.kv.Get(ctx, kvKey); err == nil && len(wrapped) > 0 {
			dek, err := e.kms.UnwrapDEK(ctx, tenant, wrapped)
			if err != nil {
				return nil, fmt.Errorf("unwrap DEK v%d for tenant %q: %w", version, tenant, err)
			}
			e.deks[ck] = dek
			return dek, nil
		}
	}
	if version > 1 {
		return nil, fmt.Errorf("missing wrapped DEK v%d for tenant %q", version, tenant)
	}

	// Bootstrap version 1 DEK on first write.
	dek := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, fmt.Errorf("generate DEK: %w", err)
	}
	wrapped, err := e.kms.WrapDEK(ctx, tenant, dek)
	if err != nil {
		return nil, fmt.Errorf("wrap DEK for tenant %q: %w", tenant, err)
	}
	if e.kv != nil {
		if err := e.kv.Set(ctx, kvKey, wrapped, 0); err != nil {
			return nil, fmt.Errorf("persist wrapped DEK: %w", err)
		}
		_ = e.kv.Set(ctx, dekActiveVersionKVKey(tenant), []byte("1"), 0)
	}
	e.deks[ck] = dek
	e.activeVer[tenant] = 1
	return dek, nil
}

// RotateTenantDEK generates and wraps a new DEK version for tenant, switches
// new writes to the new version, and re-encrypts existing nodes across namespaces.
// Prior DEK versions remain persisted so concurrent reads and historical versions
// remain decryptable without downtime.
func (e *EncryptedGraphStore) RotateTenantDEK(ctx context.Context, tenant string, namespaces []string) (*DEKRotationReport, error) {
	if tenant == "" {
		return nil, fmt.Errorf("tenant is required for DEK rotation")
	}
	prevVer := e.activeDEKVersion(ctx, tenant)
	// Ensure version 1 exists if rotating before any writes occurred.
	if _, err := e.tenantDEKVersion(ctx, tenant, prevVer); err != nil {
		return nil, err
	}

	newVer := prevVer + 1
	newDEK := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, newDEK); err != nil {
		return nil, fmt.Errorf("generate rotated DEK: %w", err)
	}
	wrapped, err := e.kms.WrapDEK(ctx, tenant, newDEK)
	if err != nil {
		return nil, fmt.Errorf("wrap rotated DEK v%d: %w", newVer, err)
	}

	e.mu.Lock()
	if e.kv != nil {
		if err := e.kv.Set(ctx, dekVersionKVKey(tenant, newVer), wrapped, 0); err != nil {
			e.mu.Unlock()
			return nil, fmt.Errorf("persist rotated DEK v%d: %w", newVer, err)
		}
		if err := e.kv.Set(ctx, dekActiveVersionKVKey(tenant), []byte(strconv.Itoa(newVer)), 0); err != nil {
			e.mu.Unlock()
			return nil, fmt.Errorf("update active DEK version: %w", err)
		}
	}
	e.deks[dekCacheKey(tenant, newVer)] = newDEK
	e.activeVer[tenant] = newVer
	e.mu.Unlock()

	reencrypted := 0
	for _, ns := range namespaces {
		nodes, err := e.AllNodes(ctx, ns)
		if err != nil {
			return nil, fmt.Errorf("list nodes for rotation in %q: %w", ns, err)
		}
		for _, n := range nodes {
			if err := e.UpsertNode(ctx, n); err != nil {
				return nil, fmt.Errorf("re-encrypt node %s in %q: %w", n.ID, ns, err)
			}
			reencrypted++
		}
	}

	return &DEKRotationReport{
		Tenant:          tenant,
		PreviousVersion: prevVer,
		NewVersion:      newVer,
		KeyID:           e.kms.KeyID(),
		Reencrypted:     reencrypted,
		Namespaces:      namespaces,
		RotatedAt:       time.Now().UTC(),
	}, nil
}
