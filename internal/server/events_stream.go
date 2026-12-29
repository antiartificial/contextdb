package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/antiartificial/contextdb/internal/store"
)

// EventBroker fans out live namespace events to active SSE and gRPC stream
// subscribers with bounded buffers so slow consumers never block writers.
type EventBroker struct {
	mu      sync.RWMutex
	subs    map[string]map[*eventSubscriber]struct{}
	dropped atomic.Int64
}

type eventSubscriber struct {
	ch chan store.Event
}

// NewEventBroker constructs an empty event broker.
func NewEventBroker() *EventBroker {
	return &EventBroker{
		subs: make(map[string]map[*eventSubscriber]struct{}),
	}
}

// Subscribe registers a bounded subscriber for ns and returns its channel and
// an idempotent unsubscribe function.
func (b *EventBroker) Subscribe(ns string, bufSize int) (<-chan store.Event, func()) {
	if bufSize <= 0 {
		bufSize = 64
	}
	sub := &eventSubscriber{ch: make(chan store.Event, bufSize)}
	b.mu.Lock()
	if b.subs[ns] == nil {
		b.subs[ns] = make(map[*eventSubscriber]struct{})
	}
	b.subs[ns][sub] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	return sub.ch, func() {
		once.Do(func() {
			b.mu.Lock()
			if set := b.subs[ns]; set != nil {
				delete(set, sub)
				if len(set) == 0 {
					delete(b.subs, ns)
				}
			}
			b.mu.Unlock()
		})
	}
}

// Publish fans out ev to all subscribers of ev.Namespace without blocking.
// Subscribers whose buffers are full have the event dropped and Dropped() incremented.
func (b *EventBroker) Publish(ev store.Event) {
	if b == nil {
		return
	}
	b.mu.RLock()
	set := b.subs[ev.Namespace]
	for sub := range set {
		select {
		case sub.ch <- ev:
		default:
			b.dropped.Add(1)
		}
	}
	b.mu.RUnlock()
}

// Dropped returns the total number of events dropped due to slow consumers.
func (b *EventBroker) Dropped() int64 {
	return b.dropped.Load()
}

type eventStreamFilter struct {
	Types    map[string]bool
	SourceID string
}

func parseEventFilter(typesCSV, sourceID string) eventStreamFilter {
	f := eventStreamFilter{SourceID: strings.TrimSpace(sourceID)}
	if strings.TrimSpace(typesCSV) != "" {
		f.Types = make(map[string]bool)
		for _, part := range strings.Split(typesCSV, ",") {
			if p := strings.TrimSpace(part); p != "" {
				f.Types[p] = true
			}
		}
	}
	return f
}

func eventPayloadMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func (f eventStreamFilter) matches(ev store.Event) bool {
	if len(f.Types) > 0 && !f.Types[string(ev.Type)] {
		return false
	}
	if f.SourceID != "" {
		m := eventPayloadMap(ev.Payload)
		src, _ := m["source_id"].(string)
		if src != f.SourceID {
			return false
		}
	}
	return true
}

func streamNamespaceEvents(
	ctx context.Context,
	evlog store.EventLog,
	broker *EventBroker,
	ns string,
	since time.Time,
	lastEventID string,
	filter eventStreamFilter,
	pollInterval time.Duration,
	heartbeatInterval time.Duration,
	emit func(store.Event) error,
	heartbeat func() error,
) error {
	if pollInterval <= 0 {
		pollInterval = 250 * time.Millisecond
	}
	if heartbeatInterval <= 0 {
		heartbeatInterval = 15 * time.Second
	}

	seen := make(map[uuid.UUID]struct{})
	lastSeen := since
	if lastSeen.IsZero() && lastEventID == "" {
		lastSeen = time.Now()
	}

	// Replay backlog from EventLog when since or Last-Event-ID is provided.
	if evlog != nil && (!since.IsZero() || lastEventID != "") {
		replayAfter := since
		if replayAfter.IsZero() {
			replayAfter = time.Time{}
		}
		events, err := evlog.SinceAll(ctx, ns, replayAfter)
		if err != nil {
			return err
		}
		skipUntilFound := lastEventID != ""
		for _, ev := range events {
			if skipUntilFound {
				if ev.ID.String() == lastEventID {
					skipUntilFound = false
					seen[ev.ID] = struct{}{}
					if ev.TxTime.After(lastSeen) {
						lastSeen = ev.TxTime
					}
				}
				continue
			}
			if ev.TxTime.After(lastSeen) {
				lastSeen = ev.TxTime
			}
			if !filter.matches(ev) {
				continue
			}
			seen[ev.ID] = struct{}{}
			if err := emit(ev); err != nil {
				return err
			}
		}
	}

	var liveCh <-chan store.Event
	if broker != nil {
		var unsub func()
		liveCh, unsub = broker.Subscribe(ns, 64)
		defer unsub()
	}

	pollTicker := time.NewTicker(pollInterval)
	defer pollTicker.Stop()
	hbTicker := time.NewTicker(heartbeatInterval)
	defer hbTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev := <-liveCh:
			if _, dup := seen[ev.ID]; dup {
				continue
			}
			if ev.TxTime.After(lastSeen) {
				lastSeen = ev.TxTime
			}
			if !filter.matches(ev) {
				continue
			}
			seen[ev.ID] = struct{}{}
			if err := emit(ev); err != nil {
				return err
			}
		case <-pollTicker.C:
			if evlog == nil {
				continue
			}
			events, err := evlog.SinceAll(ctx, ns, lastSeen)
			if err != nil {
				return err
			}
			for _, ev := range events {
				if _, dup := seen[ev.ID]; dup {
					continue
				}
				if ev.TxTime.After(lastSeen) {
					lastSeen = ev.TxTime
				}
				if !filter.matches(ev) {
					continue
				}
				seen[ev.ID] = struct{}{}
				if err := emit(ev); err != nil {
					return err
				}
			}
		case <-hbTicker.C:
			if heartbeat != nil {
				if err := heartbeat(); err != nil {
					return err
				}
			}
		}
	}
}

func (s *RESTServer) handleEventStream(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("streaming not supported"))
		return
	}

	// Clear the server's default HTTP WriteTimeout for this long-lived SSE response.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	var since time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid since timestamp: %w", err))
			return
		}
		since = parsed
	}
	lastID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if lastID == "" {
		lastID = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	filter := parseEventFilter(r.URL.Query().Get("types"), r.URL.Query().Get("source_id"))

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	_, _, _, evlog := s.db.Stores()
	_ = streamNamespaceEvents(
		r.Context(),
		evlog,
		s.broker,
		ns,
		since,
		lastID,
		filter,
		150*time.Millisecond,
		15*time.Second,
		func(ev store.Event) error {
			msg := GRPCEventMessage{
				ID:        ev.ID.String(),
				Namespace: ev.Namespace,
				Type:      string(ev.Type),
				Payload:   eventPayloadMap(ev.Payload),
				TxTime:    ev.TxTime,
			}
			raw, err := json.Marshal(msg)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID.String(), string(ev.Type), raw); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		},
		func() error {
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		},
	)
}

// GRPCWatchEventsRequest subscribes to live namespace belief-change events.
type GRPCWatchEventsRequest struct {
	Namespace   string     `json:"namespace"`
	Types       []string   `json:"types,omitempty"`
	SourceID    string     `json:"source_id,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	LastEventID string     `json:"last_event_id,omitempty"`
}

// GRPCEventMessage is a streamed namespace event delivered by WatchEvents.
type GRPCEventMessage struct {
	ID        string         `json:"id"`
	Namespace string         `json:"namespace"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload,omitempty"`
	TxTime    time.Time      `json:"tx_time"`
}

func (s *GRPCService) handleWatchEvents(_ interface{}, stream grpc.ServerStream) error {
	var req GRPCWatchEventsRequest
	if err := stream.RecvMsg(&req); err != nil {
		return status.Errorf(codes.InvalidArgument, "recv watch request: %v", err)
	}
	if strings.TrimSpace(req.Namespace) == "" {
		return status.Error(codes.InvalidArgument, "namespace is required")
	}
	ns := scopeNamespace(stream.Context(), req.Namespace)
	var since time.Time
	if req.Since != nil {
		since = *req.Since
	}
	filter := parseEventFilter(strings.Join(req.Types, ","), req.SourceID)

	return streamNamespaceEvents(
		stream.Context(),
		s.log,
		s.broker,
		ns,
		since,
		req.LastEventID,
		filter,
		150*time.Millisecond,
		15*time.Second,
		func(ev store.Event) error {
			return stream.SendMsg(&GRPCEventMessage{
				ID:        ev.ID.String(),
				Namespace: ev.Namespace,
				Type:      string(ev.Type),
				Payload:   eventPayloadMap(ev.Payload),
				TxTime:    ev.TxTime,
			})
		},
		nil,
	)
}
