package observe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SpanRecord represents a finished trace span exported over OTLP/HTTP JSON.
type SpanRecord struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	Name         string
	StartTime    time.Time
	EndTime      time.Time
	StatusCode   int
	Attributes   map[string]string
}

// Tracer exports spans asynchronously to an OpenTelemetry OTLP/HTTP JSON
// endpoint (OTEL_EXPORTER_OTLP_ENDPOINT). A nil Tracer is a zero-overhead no-op.
type Tracer struct {
	endpoint    string
	serviceName string
	client      *http.Client
	ch          chan SpanRecord
	done        chan struct{}
	closeOnce   sync.Once
}

// NewTracer returns an active OTLP/HTTP JSON tracer when endpoint is non-empty,
// or nil (no-op) when endpoint is blank.
func NewTracer(endpoint, serviceName string) *Tracer {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil
	}
	if !strings.HasSuffix(endpoint, "/v1/traces") {
		endpoint = strings.TrimRight(endpoint, "/") + "/v1/traces"
	}
	if strings.TrimSpace(serviceName) == "" {
		serviceName = "contextdb"
	}
	t := &Tracer{
		endpoint:    endpoint,
		serviceName: serviceName,
		client:      &http.Client{Timeout: 5 * time.Second},
		ch:          make(chan SpanRecord, 1024),
		done:        make(chan struct{}),
	}
	go t.loop()
	return t
}

// Record enqueues a finished span without blocking the caller. If the internal
// buffer is full, the span is dropped to protect request latency.
func (t *Tracer) Record(s SpanRecord) {
	if t == nil {
		return
	}
	select {
	case t.ch <- s:
	default:
	}
}

// Shutdown flushes queued spans and stops the background exporter.
func (t *Tracer) Shutdown(ctx context.Context) {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		close(t.ch)
	})
	select {
	case <-t.done:
	case <-ctx.Done():
	}
}

func (t *Tracer) loop() {
	defer close(t.done)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	batch := make([]SpanRecord, 0, 64)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		t.exportBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case s, ok := <-t.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, s)
			if len(batch) >= 64 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (t *Tracer) exportBatch(spans []SpanRecord) {
	type otlpAnyValue struct {
		StringValue string `json:"stringValue"`
	}
	type otlpKV struct {
		Key   string       `json:"key"`
		Value otlpAnyValue `json:"value"`
	}
	type otlpStatus struct {
		Code int `json:"code"`
	}
	type otlpSpan struct {
		TraceID           string     `json:"traceId"`
		SpanID            string     `json:"spanId"`
		ParentSpanID      string     `json:"parentSpanId,omitempty"`
		Name              string     `json:"name"`
		Kind              int        `json:"kind"`
		StartTimeUnixNano string     `json:"startTimeUnixNano"`
		EndTimeUnixNano   string     `json:"endTimeUnixNano"`
		Attributes        []otlpKV   `json:"attributes,omitempty"`
		Status            otlpStatus `json:"status"`
	}

	wireSpans := make([]otlpSpan, 0, len(spans))
	for _, s := range spans {
		attrs := make([]otlpKV, 0, len(s.Attributes))
		for k, v := range s.Attributes {
			attrs = append(attrs, otlpKV{Key: k, Value: otlpAnyValue{StringValue: v}})
		}
		statusCode := 1 // OK
		if s.StatusCode >= 500 {
			statusCode = 2 // ERROR
		}
		wireSpans = append(wireSpans, otlpSpan{
			TraceID:           s.TraceID,
			SpanID:            s.SpanID,
			ParentSpanID:      s.ParentSpanID,
			Name:              s.Name,
			Kind:              2, // SPAN_KIND_SERVER
			StartTimeUnixNano: strconv.FormatInt(s.StartTime.UnixNano(), 10),
			EndTimeUnixNano:   strconv.FormatInt(s.EndTime.UnixNano(), 10),
			Attributes:        attrs,
			Status:            otlpStatus{Code: statusCode},
		})
	}

	payload := map[string]any{
		"resourceSpans": []map[string]any{
			{
				"resource": map[string]any{
					"attributes": []otlpKV{
						{Key: "service.name", Value: otlpAnyValue{StringValue: t.serviceName}},
					},
				},
				"scopeSpans": []map[string]any{
					{
						"scope": map[string]any{"name": "contextdb/server"},
						"spans": wireSpans,
					},
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.client.Do(req)
	if err != nil {
		return
	}
	_ = resp.Body.Close()
}

// ParseTraceparent extracts (traceID, parentSpanID) from a W3C traceparent header.
func ParseTraceparent(header string) (string, string, bool) {
	parts := strings.Split(strings.TrimSpace(header), "-")
	if len(parts) != 4 {
		return "", "", false
	}
	if len(parts[1]) != 32 || len(parts[2]) != 16 {
		return "", "", false
	}
	if _, err := hex.DecodeString(parts[1]); err != nil {
		return "", "", false
	}
	if _, err := hex.DecodeString(parts[2]); err != nil {
		return "", "", false
	}
	return strings.ToLower(parts[1]), strings.ToLower(parts[2]), true
}

// NewTraceID returns a random 16-byte lowercase hex W3C trace ID.
func NewTraceID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// NewSpanID returns a random 8-byte lowercase hex W3C span ID.
func NewSpanID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
