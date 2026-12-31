package client

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// GovernancePolicy loads the persisted GovernancePolicy for this namespace, or nil if none is set.
func (h *NamespaceHandle) GovernancePolicy(ctx context.Context) (*core.GovernancePolicy, error) {
	if h == nil || h.db == nil || h.db.kv == nil {
		return nil, nil
	}
	raw, err := h.db.kv.Get(ctx, core.GovernancePolicyKVKey(h.cfg.ID))
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var pol core.GovernancePolicy
	if err := json.Unmarshal(raw, &pol); err != nil {
		return nil, fmt.Errorf("decode governance policy: %w", err)
	}
	return &pol, nil
}

// SetGovernancePolicy saves a declarative GovernancePolicy for this namespace.
func (h *NamespaceHandle) SetGovernancePolicy(ctx context.Context, pol core.GovernancePolicy) (*core.GovernancePolicy, error) {
	if h == nil || h.db == nil || h.db.kv == nil {
		return nil, fmt.Errorf("kv store unavailable for governance policy")
	}
	pol.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(pol)
	if err != nil {
		return nil, err
	}
	if err := h.db.kv.Set(ctx, core.GovernancePolicyKVKey(h.cfg.ID), raw, 0); err != nil {
		return nil, fmt.Errorf("persist governance policy: %w", err)
	}
	return &pol, nil
}

// VerifyAuditChain verifies the SHA-256 hash-chained event log for this namespace.
func (h *NamespaceHandle) VerifyAuditChain(ctx context.Context) (*AuditChainReport, error) {
	if h == nil || h.db == nil || h.db.log == nil {
		return nil, fmt.Errorf("event log unavailable")
	}
	return store.VerifyAuditChain(ctx, h.db.log, h.cfg.ID)
}
