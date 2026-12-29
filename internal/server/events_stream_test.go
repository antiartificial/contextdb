package server

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestEventBrokerSlowConsumerNeverBlocksPublisher(t *testing.T) {
	b := NewEventBroker()
	ch, unsub := b.Subscribe("ops", 2)
	defer unsub()

	for i := 0; i < 10; i++ {
		b.Publish(store.Event{
			ID:        uuid.New(),
			Namespace: "ops",
			Type:      "conflict_detected",
			TxTime:    time.Now(),
		})
	}
	if got := len(ch); got != 2 {
		t.Fatalf("channel buffered %d events, want 2", got)
	}
	if dropped := b.Dropped(); dropped != 8 {
		t.Fatalf("dropped = %d, want 8", dropped)
	}
}

func TestRESTEventStreamReplayFilterAndAuth(t *testing.T) {
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	_, _, _, evlog := db.Stores()
	t0 := time.Now().Add(-5 * time.Second).UTC()
	ev1 := store.Event{ID: uuid.New(), Namespace: "acme/ops", Type: store.EventType("write"), Payload: []byte(`{"source_id":"s1"}`), TxTime: t0}
	ev2 := store.Event{ID: uuid.New(), Namespace: "acme/ops", Type: store.EventType("conflict_detected"), Payload: []byte(`{"source_id":"s2"}`), TxTime: t0.Add(time.Second)}
	ev3 := store.Event{ID: uuid.New(), Namespace: "acme/ops", Type: store.EventType("claim_refuted"), Payload: []byte(`{"source_id":"s2"}`), TxTime: t0.Add(2 * time.Second)}
	for _, ev := range []store.Event{ev1, ev2, ev3} {
		if err := evlog.Append(context.Background(), ev); err != nil {
			t.Fatalf("append event: %v", err)
		}
	}

	auth, err := NewTokenRegistry(`["acme:read:r-secret"]`)
	if err != nil {
		t.Fatalf("NewTokenRegistry: %v", err)
	}
	restSrv := NewRESTServer(db)
	ts := httptest.NewServer(auth.Middleware(TenantMiddleware(restSrv.Handler())))
	defer ts.Close()

	// Unauthenticated request rejected with 401.
	resp401, err := ts.Client().Get(ts.URL + "/v1/namespaces/ops/events/stream")
	if err != nil {
		t.Fatalf("get unauth: %v", err)
	}
	resp401.Body.Close()
	if resp401.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", resp401.StatusCode)
	}

	// Authenticated SSE with Last-Event-ID=ev1 and types=claim_refuted must replay only ev3.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v1/namespaces/ops/events/stream?types=claim_refuted&source_id=s2", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer acme:read:r-secret")
	req.Header.Set("Last-Event-ID", ev1.ID.String())

	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	var gotID, gotEvent, gotData string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "id: ") {
			gotID = strings.TrimPrefix(line, "id: ")
		} else if strings.HasPrefix(line, "event: ") {
			gotEvent = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			gotData = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	if gotID != ev3.ID.String() || gotEvent != "claim_refuted" || !strings.Contains(gotData, `"source_id":"s2"`) {
		t.Fatalf("unexpected SSE event: id=%q event=%q data=%q", gotID, gotEvent, gotData)
	}
}

func TestGRPCWatchEventsStreaming(t *testing.T) {
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	_, _, _, evlog := db.Stores()
	t0 := time.Now().Add(-2 * time.Second).UTC()
	ev := store.Event{ID: uuid.New(), Namespace: "acme/ops", Type: store.EventType("conflict_detected"), Payload: []byte(`{"source_id":"src-a"}`), TxTime: t0}
	if err := evlog.Append(context.Background(), ev); err != nil {
		t.Fatalf("append event: %v", err)
	}

	srv := New(db, nil, Config{
		GRPCAddr:   "127.0.0.1:0",
		RESTAddr:   "127.0.0.1:0",
		AuthTokens: `["acme:read:r-secret"]`,
	}, nil)
	// Start direct gRPC listener on ephemeral port for deterministic testing.
	auth, err := NewTokenRegistry(`["acme:read:r-secret"]`)
	if err != nil {
		t.Fatal(err)
	}
	_ = srv
	grpcSrv := grpc.NewServer(
		grpc.ChainStreamInterceptor(auth.GRPCStreamInterceptor(), TenantStreamInterceptor()),
		FormatGRPCCodec(),
	)
	NewGRPCService(db).Register(grpcSrv)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(GRPCCodec{})),
	)
	if err != nil {
		t.Fatalf("dial grpc: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer acme:read:r-secret")

	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{StreamName: "WatchEvents", ServerStreams: true}, "/contextdb.v1.ContextDB/WatchEvents")
	if err != nil {
		t.Fatalf("NewStream WatchEvents: %v", err)
	}
	since := t0.Add(-time.Second)
	if err := stream.SendMsg(&GRPCWatchEventsRequest{
		Namespace: "ops",
		Types:     []string{"conflict_detected"},
		Since:     &since,
	}); err != nil {
		t.Fatalf("SendMsg: %v", err)
	}
	if err := stream.CloseSend(); err != nil {
		t.Fatalf("CloseSend: %v", err)
	}

	var msg GRPCEventMessage
	if err := stream.RecvMsg(&msg); err != nil {
		t.Fatalf("RecvMsg: %v", err)
	}
	if msg.ID != ev.ID.String() || msg.Type != "conflict_detected" || msg.Namespace != "acme/ops" {
		t.Fatalf("unexpected WatchEvents msg: %+v", msg)
	}
}
