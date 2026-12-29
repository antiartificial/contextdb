package badger

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	badgerdb "github.com/dgraph-io/badger/v4"
	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/store"
)

const (
	prefixEvent   = "ev/"
	prefixEventID = "ev-id/"
)

// EventLog implements store.EventLog backed by BadgerDB.
type EventLog struct {
	db *badgerdb.DB
}

// NewEventLog returns an EventLog backed by the given BadgerDB instance.
func NewEventLog(db *badgerdb.DB) *EventLog {
	return &EventLog{db: db}
}

func eventKey(ns string, txTime time.Time, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%020d/%s", prefixEvent, ns, txTime.UnixNano(), id))
}

func eventNSPrefix(ns string) []byte {
	return []byte(fmt.Sprintf("%s%s/", prefixEvent, ns))
}

func eventIDKey(id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s", prefixEventID, id))
}

func (l *EventLog) Append(_ context.Context, e store.Event) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.TxTime.IsZero() {
		e.TxTime = time.Now()
	}

	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}

	mainKey := eventKey(e.Namespace, e.TxTime, e.ID)
	return l.db.Update(func(txn *badgerdb.Txn) error {
		if err := txn.Set(mainKey, data); err != nil {
			return err
		}
		return txn.Set(eventIDKey(e.ID), mainKey)
	})
}

func (l *EventLog) Since(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	var events []store.Event
	prefix := eventNSPrefix(ns)
	seekKey := []byte(fmt.Sprintf("%s%s/%020d/", prefixEvent, ns, after.UnixNano()))

	err := l.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(seekKey); it.ValidForPrefix(prefix); it.Next() {
			var e store.Event
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &e)
			}); err != nil {
				continue
			}
			if e.Namespace != ns {
				continue
			}
			if e.TxTime.After(after) && !e.Processed {
				events = append(events, e)
			}
		}
		return nil
	})
	return events, err
}

func (l *EventLog) SinceAll(_ context.Context, ns string, after time.Time) ([]store.Event, error) {
	var events []store.Event
	prefix := eventNSPrefix(ns)
	seekKey := []byte(fmt.Sprintf("%s%s/%020d/", prefixEvent, ns, after.UnixNano()))

	err := l.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(seekKey); it.ValidForPrefix(prefix); it.Next() {
			var e store.Event
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &e)
			}); err != nil {
				continue
			}
			if e.Namespace != ns {
				continue
			}
			if e.TxTime.After(after) {
				events = append(events, e)
			}
		}
		return nil
	})
	return events, err
}

func (l *EventLog) MarkProcessed(_ context.Context, eventID uuid.UUID) error {
	return l.db.Update(func(txn *badgerdb.Txn) error {
		// Fast path: O(1) lookup via ev-id/<eventID> secondary index.
		if idxItem, err := txn.Get(eventIDKey(eventID)); err == nil {
			var mainKey []byte
			if err := idxItem.Value(func(val []byte) error {
				mainKey = append([]byte(nil), val...)
				return nil
			}); err == nil && len(mainKey) > 0 {
				if item, err := txn.Get(mainKey); err == nil {
					var e store.Event
					if err := item.Value(func(val []byte) error { return json.Unmarshal(val, &e) }); err == nil {
						e.Processed = true
						data, err := json.Marshal(e)
						if err != nil {
							return err
						}
						return txn.Set(mainKey, data)
					}
				}
			}
		}

		// Fallback for legacy databases written before ev-id/ existed.
		prefix := []byte(prefixEvent)
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var e store.Event
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &e)
			}); err != nil {
				continue
			}
			if e.ID == eventID {
				e.Processed = true
				data, err := json.Marshal(e)
				if err != nil {
					return err
				}
				k := it.Item().KeyCopy(nil)
				if err := txn.Set(k, data); err != nil {
					return err
				}
				return txn.Set(eventIDKey(eventID), k)
			}
		}
		return nil
	})
}

// HasEvent reports whether eventID exists in namespace ns.
func (l *EventLog) HasEvent(_ context.Context, ns string, eventID uuid.UUID) (bool, error) {
	found := false
	err := l.db.View(func(txn *badgerdb.Txn) error {
		idxItem, err := txn.Get(eventIDKey(eventID))
		if err == nil {
			var mainKey []byte
			if err := idxItem.Value(func(val []byte) error {
				mainKey = append([]byte(nil), val...)
				return nil
			}); err != nil {
				return err
			}
			item, err := txn.Get(mainKey)
			if err != nil {
				if err == badgerdb.ErrKeyNotFound {
					return nil
				}
				return err
			}
			var e store.Event
			if err := item.Value(func(val []byte) error { return json.Unmarshal(val, &e) }); err != nil {
				return err
			}
			found = e.Namespace == ns
			return nil
		}
		if err != badgerdb.ErrKeyNotFound {
			return err
		}
		return nil
	})
	return found, err
}

// WriteIntentEvents returns write intent, stage, and completion events for operationID in ns.
func (l *EventLog) WriteIntentEvents(ctx context.Context, ns string, operationID uuid.UUID) ([]store.Event, error) {
	// Fast check: if the intent ID itself is not present in the ev-id/ index,
	// there cannot be a known write intent for this operationID.
	exists, err := l.HasEvent(ctx, ns, operationID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	events, err := l.SinceAll(ctx, ns, time.Time{})
	if err != nil {
		return nil, err
	}
	var out []store.Event
	for _, e := range events {
		switch e.Type {
		case store.EventWriteIntent, store.EventWriteStage, store.EventWriteComplete:
			out = append(out, e)
		}
	}
	return out, nil
}
