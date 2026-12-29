package observe_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/observe"
)

func TestTracerExportsOTLPJSONPayload(t *testing.T) {
	var mu sync.Mutex
	var payloads []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var doc map[string]any
		if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
			t.Errorf("decode OTLP payload: %v", err)
		}
		mu.Lock()
		payloads = append(payloads, doc)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	tracer := observe.NewTracer(srv.URL, "contextdb-test")
	if tracer == nil {
		t.Fatal("expected active tracer")
	}

	tid, pid, ok := observe.ParseTraceparent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	if !ok || tid != "4bf92f3577b34da6a3ce929d0e0e4736" || pid != "00f067aa0ba902b7" {
		t.Fatalf("ParseTraceparent failed: ok=%v tid=%q pid=%q", ok, tid, pid)
	}

	now := time.Now()
	tracer.Record(observe.SpanRecord{
		TraceID:      tid,
		SpanID:       observe.NewSpanID(),
		ParentSpanID: pid,
		Name:         "POST /v1/namespaces/{ns}/retrieve",
		StartTime:    now,
		EndTime:      now.Add(5 * time.Millisecond),
		StatusCode:   200,
		Attributes:   map[string]string{"http.method": "POST", "contextdb.tenant": "acme"},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tracer.Shutdown(ctx)

	mu.Lock()
	defer mu.Unlock()
	if len(payloads) != 1 {
		t.Fatalf("expected 1 OTLP export batch, got %d", len(payloads))
	}
	rs, ok := payloads[0]["resourceSpans"].([]any)
	if !ok || len(rs) != 1 {
		t.Fatalf("unexpected resourceSpans: %+v", payloads[0])
	}
}
