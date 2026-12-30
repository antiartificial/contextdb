package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

const auditChainGenesis = "genesis"

var auditChainMu sync.Mutex

// AuditChainReport summarizes tamper-evidence verification across a namespace's
// hash-chained EventLog entries.
type AuditChainReport struct {
	Namespace     string `json:"namespace"`
	TotalEvents   int    `json:"total_events"`
	ChainedEvents int    `json:"chained_events"`
	Valid         bool   `json:"valid"`
	BrokenIndex   int    `json:"broken_index"`
	BrokenEventID string `json:"broken_event_id,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

func computeEventHash(prevHash string, ev Event, canonicalBody []byte) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s|",
		prevHash,
		ev.ID.String(),
		ev.Namespace,
		string(ev.Type),
		ev.TxTime.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
	)
	_, _ = h.Write(canonicalBody)
	return hex.EncodeToString(h.Sum(nil))
}

func canonicalPayloadWithoutChain(raw []byte) (map[string]any, []byte, error) {
	m := make(map[string]any)
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			m["raw"] = string(raw)
		}
	}
	clean := make(map[string]any, len(m))
	for k, v := range m {
		if k == "prev_event_hash" || k == "event_hash" {
			continue
		}
		clean[k] = v
	}
	canonical, err := json.Marshal(clean) // Go encoding/json sorts map keys deterministically
	if err != nil {
		return nil, nil, err
	}
	return m, canonical, nil
}

// AppendChainedEvent links ev to the latest chained event hash in ev.Namespace
// and appends the hash-chained event to evlog.
func AppendChainedEvent(ctx context.Context, evlog EventLog, ev Event) error {
	if evlog == nil {
		return nil
	}
	if ev.ID == uuid.Nil {
		ev.ID = uuid.New()
	}
	if ev.TxTime.IsZero() {
		ev.TxTime = time.Now().UTC().Truncate(time.Microsecond)
	} else {
		ev.TxTime = ev.TxTime.UTC().Truncate(time.Microsecond)
	}

	auditChainMu.Lock()
	defer auditChainMu.Unlock()

	prevHash := auditChainGenesis
	existing, err := evlog.SinceAll(ctx, ev.Namespace, time.Time{})
	if err == nil {
		for i := len(existing) - 1; i >= 0; i-- {
			var pm map[string]any
			if len(existing[i].Payload) > 0 && json.Unmarshal(existing[i].Payload, &pm) == nil {
				if eh, ok := pm["event_hash"].(string); ok && eh != "" {
					prevHash = eh
					break
				}
			}
		}
	}

	m, canonical, err := canonicalPayloadWithoutChain(ev.Payload)
	if err != nil {
		return fmt.Errorf("canonicalize audit event: %w", err)
	}
	m["prev_event_hash"] = prevHash
	m["event_hash"] = computeEventHash(prevHash, ev, canonical)
	chainedPayload, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("marshal chained audit event: %w", err)
	}
	ev.Payload = chainedPayload
	return evlog.Append(ctx, ev)
}

// VerifyAuditChain walks all hash-chained events in ns and verifies unbroken
// SHA-256 chain continuity and payload integrity.
func VerifyAuditChain(ctx context.Context, evlog EventLog, ns string) (*AuditChainReport, error) {
	if evlog == nil {
		return &AuditChainReport{Namespace: ns, Valid: true, BrokenIndex: -1}, nil
	}
	events, err := evlog.SinceAll(ctx, ns, time.Time{})
	if err != nil {
		return nil, fmt.Errorf("load audit events: %w", err)
	}

	report := &AuditChainReport{
		Namespace:   ns,
		TotalEvents: len(events),
		Valid:       true,
		BrokenIndex: -1,
	}

	expectedPrev := auditChainGenesis
	chainIdx := 0
	for _, ev := range events {
		var m map[string]any
		if len(ev.Payload) == 0 || json.Unmarshal(ev.Payload, &m) != nil {
			continue
		}
		gotHash, hasHash := m["event_hash"].(string)
		gotPrev, hasPrev := m["prev_event_hash"].(string)
		if !hasHash && !hasPrev {
			// Legacy unchained event recorded before v1.3.0.
			continue
		}
		report.ChainedEvents++
		if gotPrev != expectedPrev {
			report.Valid = false
			report.BrokenIndex = chainIdx
			report.BrokenEventID = ev.ID.String()
			report.Reason = fmt.Sprintf("prev_event_hash mismatch at chained event %d (missing or reordered prior event)", chainIdx)
			return report, nil
		}
		_, canonical, err := canonicalPayloadWithoutChain(ev.Payload)
		if err != nil {
			report.Valid = false
			report.BrokenIndex = chainIdx
			report.BrokenEventID = ev.ID.String()
			report.Reason = fmt.Sprintf("failed to canonicalize payload: %v", err)
			return report, nil
		}
		wantHash := computeEventHash(expectedPrev, ev, canonical)
		if gotHash != wantHash {
			report.Valid = false
			report.BrokenIndex = chainIdx
			report.BrokenEventID = ev.ID.String()
			report.Reason = fmt.Sprintf("event_hash mismatch at chained event %d (tampered payload or metadata)", chainIdx)
			return report, nil
		}
		expectedPrev = gotHash
		chainIdx++
	}
	return report, nil
}
