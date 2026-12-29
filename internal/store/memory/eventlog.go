package memory

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/store"
)

// EventLog is an append-only in-memory event log.
type EventLog struct {
	mu     sync.RWMutex
	events []store.Event
	byID   map[uuid.UUID]int
	byOp   map[string][]int
}

func NewEventLog() *EventLog {
	return &EventLog{
		byID: make(map[uuid.UUID]int),
		byOp: make(map[string][]int),
	}
}

func opIndexKey(ns string, opID uuid.UUID) string {
	return ns + "\x00" + opID.String()
}

func (l *EventLog) Append(_ context.Context, e store.Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.TxTime.IsZero() {
		e.TxTime = time.Now()
	}
	if l.byID == nil {
		l.byID = make(map[uuid.UUID]int)
	}
	if l.byOp == nil {
		l.byOp = make(map[string][]int)
	}
	idx := len(l.events)
	l.events = append(l.events, e)
	l.byID[e.ID] = idx

	switch e.Type {
	case store.EventWriteIntent:
		var p struct {
			ID uuid.UUID `json:"id"`
		}
		opID := e.ID
		if json.Unmarshal(e.Payload, &p) == nil && p.ID != uuid.Nil {
			opID = p.ID
		}
		k := opIndexKey(e.Namespace, opID)
		l.byOp[k] = append(l.byOp[k], idx)
	case store.EventWriteStage, store.EventWriteComplete:
		var p struct {
			OperationID uuid.UUID `json:"operation_id"`
		}
		if json.Unmarshal(e.Payload, &p) == nil && p.OperationID != uuid.Nil {
			k := opIndexKey(e.Namespace, p.OperationID)
			l.byOp[k] = append(l.byOp[k], idx)
		}
	}
	return nil
}

func (l *EventLog) Since(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var out []store.Event
	for _, e := range l.events {
		if e.Namespace == ns && e.TxTime.After(after) && !e.Processed {
			out = append(out, e)
		}
	}
	return out, nil
}

func (l *EventLog) SinceAll(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var out []store.Event
	for _, e := range l.events {
		if e.Namespace == ns && e.TxTime.After(after) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (l *EventLog) MarkProcessed(_ context.Context, eventID uuid.UUID) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if idx, ok := l.byID[eventID]; ok && idx < len(l.events) {
		l.events[idx].Processed = true
		return nil
	}
	for i, e := range l.events {
		if e.ID == eventID {
			l.events[i].Processed = true
			return nil
		}
	}
	return nil
}

// HasEvent reports whether eventID exists in namespace ns in O(1).
func (l *EventLog) HasEvent(_ context.Context, ns string, eventID uuid.UUID) (bool, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if idx, ok := l.byID[eventID]; ok && idx < len(l.events) {
		return l.events[idx].Namespace == ns, nil
	}
	return false, nil
}

// WriteIntentEvents returns the write intent, stage, and completion events for operationID in ns.
func (l *EventLog) WriteIntentEvents(_ context.Context, ns string, operationID uuid.UUID) ([]store.Event, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	idxs := l.byOp[opIndexKey(ns, operationID)]
	if len(idxs) == 0 {
		return nil, nil
	}
	out := make([]store.Event, 0, len(idxs))
	for _, idx := range idxs {
		if idx < len(l.events) {
			out = append(out, l.events[idx])
		}
	}
	return out, nil
}
