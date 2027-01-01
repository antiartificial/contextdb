package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/store"
)

// EventBus distributes live namespace events to local SSE and gRPC stream
// subscribers and optionally fans them out across horizontally scaled nodes.
type EventBus interface {
	PublishEvent(ctx context.Context, ev store.Event) error
	Subscribe(ns string, bufSize int) (<-chan store.Event, func())
	Close() error
}

// PublishEvent satisfies EventBus on the local in-process EventBroker.
func (b *EventBroker) PublishEvent(_ context.Context, ev store.Event) error {
	b.Publish(ev)
	return nil
}

// Close satisfies EventBus on EventBroker.
func (b *EventBroker) Close() error { return nil }

// EventTransport is a pluggable cross-node pub/sub transport (for example,
// Postgres LISTEN/NOTIFY, Redis Pub/Sub, or NATS).
type EventTransport interface {
	Send(ctx context.Context, payload []byte) error
	Listen(ctx context.Context, onMessage func([]byte)) error
	Close() error
}

type busEnvelope struct {
	Origin string      `json:"origin"`
	Event  store.Event `json:"event"`
}

// DistributedEventBus pairs a local EventBroker with a remote EventTransport
// so events published on one replica fan out immediately to SSE and gRPC
// subscribers on every replica without duplicate local delivery.
type DistributedEventBus struct {
	nodeID    string
	local     *EventBroker
	transport EventTransport
	logger    *slog.Logger

	mu             sync.Mutex
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	started        bool
	remoteReceived atomic.Int64
	sendErrors     atomic.Int64
}

// NewDistributedEventBus builds a multi-node EventBus over transport.
func NewDistributedEventBus(nodeID string, transport EventTransport, logger *slog.Logger) *DistributedEventBus {
	if strings.TrimSpace(nodeID) == "" {
		nodeID = uuid.NewString()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &DistributedEventBus{
		nodeID:    nodeID,
		local:     NewEventBroker(),
		transport: transport,
		logger:    logger,
	}
}

// Start launches the background listener loop for remote events.
func (b *DistributedEventBus) Start(parent context.Context) {
	b.mu.Lock()
	if b.started || b.transport == nil {
		b.mu.Unlock()
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	b.cancel = cancel
	b.started = true
	b.wg.Add(1)
	b.mu.Unlock()

	go func() {
		defer b.wg.Done()
		if err := b.transport.Listen(ctx, b.handleRemotePayload); err != nil && ctx.Err() == nil {
			b.logger.Warn("distributed event bus listener stopped", "node_id", b.nodeID, "error", err)
		}
	}()
}

func (b *DistributedEventBus) handleRemotePayload(raw []byte) {
	var env busEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return
	}
	if env.Origin == b.nodeID {
		return
	}
	b.remoteReceived.Add(1)
	b.local.Publish(env.Event)
}

// PublishEvent fans out ev locally and broadcasts it to peer replicas.
func (b *DistributedEventBus) PublishEvent(ctx context.Context, ev store.Event) error {
	b.local.Publish(ev)
	if b.transport == nil {
		return nil
	}
	raw, err := encodeBusEnvelope(b.nodeID, ev, 7500)
	if err != nil {
		b.sendErrors.Add(1)
		return err
	}
	if err := b.transport.Send(ctx, raw); err != nil {
		b.sendErrors.Add(1)
		return err
	}
	return nil
}

// Subscribe registers a local namespace subscriber receiving both local and
// remote events.
func (b *DistributedEventBus) Subscribe(ns string, bufSize int) (<-chan store.Event, func()) {
	return b.local.Subscribe(ns, bufSize)
}

// Close stops the listener loop and closes the underlying transport.
func (b *DistributedEventBus) Close() error {
	b.mu.Lock()
	cancel := b.cancel
	b.cancel = nil
	b.started = false
	b.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	b.wg.Wait()
	if b.transport != nil {
		return b.transport.Close()
	}
	return nil
}

// RemoteReceived returns the count of events received from peer replicas.
func (b *DistributedEventBus) RemoteReceived() int64 { return b.remoteReceived.Load() }

// SendErrors returns the count of failed remote broadcast attempts.
func (b *DistributedEventBus) SendErrors() int64 { return b.sendErrors.Load() }

func encodeBusEnvelope(origin string, ev store.Event, maxBytes int) ([]byte, error) {
	raw, err := json.Marshal(busEnvelope{Origin: origin, Event: ev})
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && len(raw) > maxBytes {
		compact := ev
		compact.Payload = []byte(`{"truncated":true}`)
		raw, err = json.Marshal(busEnvelope{Origin: origin, Event: compact})
		if err != nil {
			return nil, err
		}
	}
	return raw, nil
}

var validPGChannelRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// ValidatePostgresChannel validates a PostgreSQL LISTEN/NOTIFY identifier.
func ValidatePostgresChannel(channel string) (string, error) {
	ch := strings.TrimSpace(channel)
	if ch == "" {
		ch = "contextdb_events"
	}
	if !validPGChannelRe.MatchString(ch) {
		return "", fmt.Errorf("invalid postgres notify channel %q", channel)
	}
	return ch, nil
}

// PostgresNotifyTransport implements EventTransport over PostgreSQL LISTEN/NOTIFY.
type PostgresNotifyTransport struct {
	pool    *pgxpool.Pool
	channel string
	logger  *slog.Logger
}

// NewPostgresEventBus opens a pgxpool for LISTEN/NOTIFY fan-out and starts listening.
func NewPostgresEventBus(ctx context.Context, dsn, channel string, logger *slog.Logger) (*DistributedEventBus, error) {
	ch, err := ValidatePostgresChannel(channel)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse event bus dsn: %w", err)
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect event bus postgres: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping event bus postgres: %w", err)
	}
	transport := &PostgresNotifyTransport{
		pool:    pool,
		channel: ch,
		logger:  logger,
	}
	bus := NewDistributedEventBus(uuid.NewString(), transport, logger)
	bus.Start(context.Background())
	return bus, nil
}

// Send broadcasts payload via pg_notify.
func (t *PostgresNotifyTransport) Send(ctx context.Context, payload []byte) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := t.pool.Exec(ctx, "SELECT pg_notify($1, $2)", t.channel, string(payload))
	return err
}

// Listen maintains a dedicated LISTEN session with automatic reconnect until ctx closes.
func (t *PostgresNotifyTransport) Listen(ctx context.Context, onMessage func([]byte)) error {
	backoff := 200 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := t.listenOnce(ctx, onMessage)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if t.logger != nil && err != nil {
			t.logger.Warn("postgres event bus disconnected; retrying", "channel", t.channel, "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
}

func (t *PostgresNotifyTransport) listenOnce(ctx context.Context, onMessage func([]byte)) error {
	conn, err := t.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "LISTEN "+t.channel); err != nil {
		return err
	}
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			return err
		}
		if n != nil && n.Payload != "" {
			onMessage([]byte(n.Payload))
		}
	}
}

// Close releases the Postgres connection pool.
func (t *PostgresNotifyTransport) Close() error {
	if t.pool != nil {
		t.pool.Close()
	}
	return nil
}
