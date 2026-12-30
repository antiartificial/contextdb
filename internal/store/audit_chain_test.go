package store_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/store"
)

type tamperableEventLog struct {
	events []store.Event
}

func (l *tamperableEventLog) Append(_ context.Context, ev store.Event) error {
	l.events = append(l.events, ev)
	return nil
}

func (l *tamperableEventLog) Since(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	return l.SinceAll(context.Background(), ns, after)
}

func (l *tamperableEventLog) SinceAll(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	var out []store.Event
	for _, ev := range l.events {
		if ev.Namespace == ns && ev.TxTime.After(after) {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (l *tamperableEventLog) MarkProcessed(_ context.Context, _ uuid.UUID) error { return nil }

func TestAuditChainDetectsMutationAndDeletion(t *testing.T) {
	ctx := context.Background()
	log := &tamperableEventLog{}
	base := time.Now().UTC().Add(-time.Minute)

	for i := 0; i < 5; i++ {
		payload, _ := json.Marshal(map[string]any{"seq": i, "action": "write"})
		err := store.AppendChainedEvent(ctx, log, store.Event{
			ID:        uuid.New(),
			Namespace: "audit-ns",
			Type:      store.EventType("claim_written"),
			Payload:   payload,
			TxTime:    base.Add(time.Duration(i) * time.Second),
		})
		if err != nil {
			t.Fatalf("AppendChainedEvent %d: %v", i, err)
		}
	}

	// 1. Untampered chain verifies cleanly.
	rep, err := store.VerifyAuditChain(ctx, log, "audit-ns")
	if err != nil || !rep.Valid || rep.ChainedEvents != 5 {
		t.Fatalf("expected valid 5-event chain, err=%v rep=%+v", err, rep)
	}

	// 2. Mutating event #2 payload breaks verification at index 2.
	orig := append([]byte(nil), log.events[2].Payload...)
	var m map[string]any
	_ = json.Unmarshal(orig, &m)
	m["action"] = "tampered"
	log.events[2].Payload, _ = json.Marshal(m)

	repMut, err := store.VerifyAuditChain(ctx, log, "audit-ns")
	if err != nil || repMut.Valid || repMut.BrokenIndex != 2 {
		t.Fatalf("expected tampered chain at index 2, err=%v rep=%+v", err, repMut)
	}
	log.events[2].Payload = orig

	// 3. Deleting event #1 breaks prev_event_hash continuity at new index 1 (original event #2).
	log.events = append(log.events[:1], log.events[2:]...)
	repDel, err := store.VerifyAuditChain(ctx, log, "audit-ns")
	if err != nil || repDel.Valid || repDel.BrokenIndex != 1 {
		t.Fatalf("expected deletion detected at index 1, err=%v rep=%+v", err, repDel)
	}
}

func TestAuditChainSurvivesPostgresMicrosecondTimestampTruncation(t *testing.T) {
	ctx := context.Background()
	log := &tamperableEventLog{}
	nanoTime := time.Date(2026, 12, 30, 6, 0, 26, 123456789, time.UTC)

	if err := store.AppendChainedEvent(ctx, log, store.Event{
		ID:        uuid.New(),
		Namespace: "pg-ts",
		Type:      store.EventType("branch_promoted"),
		Payload:   []byte(`{"branch_id":"agent-1"}`),
		TxTime:    nanoTime,
	}); err != nil {
		t.Fatalf("AppendChainedEvent: %v", err)
	}

	// Simulate PostgreSQL TIMESTAMPTZ microsecond precision truncation on read-back.
	log.events[0].TxTime = log.events[0].TxTime.Truncate(time.Microsecond)

	rep, err := store.VerifyAuditChain(ctx, log, "pg-ts")
	if err != nil || !rep.Valid || rep.ChainedEvents != 1 {
		t.Fatalf("expected valid chain after microsecond truncation, err=%v rep=%+v", err, rep)
	}
}
