package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

type memoryHubTransport struct {
	mu    sync.Mutex
	peers map[*memoryHubPeer]struct{}
}

type memoryHubPeer struct {
	hub *memoryHubTransport
	ch  chan []byte
}

func newMemoryHub() *memoryHubTransport {
	return &memoryHubTransport{peers: make(map[*memoryHubPeer]struct{})}
}

func (h *memoryHubTransport) NewPeer() *memoryHubPeer {
	p := &memoryHubPeer{hub: h, ch: make(chan []byte, 32)}
	h.mu.Lock()
	h.peers[p] = struct{}{}
	h.mu.Unlock()
	return p
}

func (p *memoryHubPeer) Send(_ context.Context, payload []byte) error {
	cp := append([]byte(nil), payload...)
	p.hub.mu.Lock()
	for peer := range p.hub.peers {
		select {
		case peer.ch <- cp:
		default:
		}
	}
	p.hub.mu.Unlock()
	return nil
}

func (p *memoryHubPeer) Listen(ctx context.Context, onMessage func([]byte)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg := <-p.ch:
			onMessage(msg)
		}
	}
}

func (p *memoryHubPeer) Close() error {
	p.hub.mu.Lock()
	delete(p.hub.peers, p)
	p.hub.mu.Unlock()
	return nil
}

func TestDistributedEventBusMultiNodeFanOut(t *testing.T) {
	hub := newMemoryHub()
	podA := NewDistributedEventBus("pod-a", hub.NewPeer(), nil)
	podB := NewDistributedEventBus("pod-b", hub.NewPeer(), nil)
	podA.Start(context.Background())
	podB.Start(context.Background())
	defer podA.Close()
	defer podB.Close()

	subA, unsubA := podA.Subscribe("ns-scale", 8)
	defer unsubA()
	subB, unsubB := podB.Subscribe("ns-scale", 8)
	defer unsubB()

	ev := store.Event{
		ID:        uuid.New(),
		Namespace: "ns-scale",
		Type:      store.EventNodeUpsert,
		Payload:   []byte(`{"source_id":"agent-1"}`),
		TxTime:    time.Now().UTC(),
	}
	if err := podA.PublishEvent(context.Background(), ev); err != nil {
		t.Fatalf("PublishEvent failed: %v", err)
	}

	// Pod A receives locally once, and ignores its own broadcast echo.
	select {
	case got := <-subA:
		if got.ID != ev.ID {
			t.Fatalf("podA got %v, want %v", got.ID, ev.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for local delivery on podA")
	}

	// Pod B receives the remote broadcast via hub transport.
	select {
	case got := <-subB:
		if got.ID != ev.ID {
			t.Fatalf("podB got %v, want %v", got.ID, ev.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for remote delivery on podB")
	}

	select {
	case dup := <-subA:
		t.Fatalf("podA received duplicate echo event: %v", dup.ID)
	case <-time.After(50 * time.Millisecond):
	}
	if podB.RemoteReceived() != 1 {
		t.Fatalf("expected podB.RemoteReceived()=1, got %d", podB.RemoteReceived())
	}
}

func TestDistributedEventBusTruncatesLargePayloadAndValidatesChannel(t *testing.T) {
	large := strings.Repeat("x", 9000)
	ev := store.Event{
		ID:        uuid.New(),
		Namespace: "ns-big",
		Type:      store.EventNodeUpsert,
		Payload:   []byte(`{"blob":"` + large + `"}`),
		TxTime:    time.Now().UTC(),
	}
	raw, err := encodeBusEnvelope("pod-1", ev, 7500)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 7500 {
		t.Fatalf("expected compact payload <= 7500 bytes, got %d", len(raw))
	}
	var env busEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env.Event.Payload), `"truncated":true`) {
		t.Fatalf("expected truncated marker, got %s", string(env.Event.Payload))
	}

	if ch, err := ValidatePostgresChannel(""); err != nil || ch != "contextdb_events" {
		t.Fatalf("default channel failed: %q %v", ch, err)
	}
	if _, err := ValidatePostgresChannel("bad; DROP TABLE nodes"); err == nil {
		t.Fatal("expected SQL injection channel name to be rejected")
	}
}

func TestRESTWritePublishesToDistributedEventBus(t *testing.T) {
	db, err := client.Open(client.Options{Mode: client.ModeEmbedded})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	hub := newMemoryHub()
	busWriter := NewDistributedEventBus("writer", hub.NewPeer(), nil)
	busReader := NewDistributedEventBus("reader", hub.NewPeer(), nil)
	busWriter.Start(context.Background())
	busReader.Start(context.Background())
	defer busWriter.Close()
	defer busReader.Close()

	sub, unsub := busReader.Subscribe("live", 8)
	defer unsub()

	rest := NewRESTServer(db).WithEventBus(busWriter)
	req := httptest.NewRequest(http.MethodPost, "/v1/namespaces/live/write", strings.NewReader(`{"content":"Scaled mode live event","source_id":"sensor-1"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rest.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("write failed: %d %s", rec.Code, rec.Body.String())
	}

	select {
	case ev := <-sub:
		if ev.Type != store.EventNodeUpsert || ev.Namespace != "live" {
			t.Fatalf("unexpected fanned-out event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for REST write event on peer pod")
	}
}
