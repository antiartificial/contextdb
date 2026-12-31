package snapshot_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/snapshot"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestIncrementalExportSinceAndObjectStoreUploadDownload(t *testing.T) {
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	tOld := time.Now().UTC().Add(-2 * time.Hour)
	tNew := time.Now().UTC().Add(-5 * time.Minute)
	cutoff := time.Now().UTC().Add(-1 * time.Hour)

	_ = graph.UpsertNode(ctx, core.Node{
		ID: uuid.New(), Namespace: "ops", Properties: map[string]any{"text": "old claim"},
		ValidFrom: tOld, TxTime: tOld,
	})
	_ = graph.UpsertNode(ctx, core.Node{
		ID: uuid.New(), Namespace: "ops", Properties: map[string]any{"text": "recent claim"},
		ValidFrom: tNew, TxTime: tNew,
	})

	var buf bytes.Buffer
	exp := snapshot.NewExporter(graph)
	if err := exp.ExportSince(ctx, "ops", cutoff, &buf); err != nil {
		t.Fatalf("ExportSince: %v", err)
	}
	counts, err := snapshot.CountArtifactRecords(buf.Bytes())
	if err != nil || counts.Nodes != 1 {
		t.Fatalf("expected exactly 1 incremental node since cutoff, err=%v counts=%+v", err, counts)
	}

	// Upload and download round-trip via mock S3/GCS HTTP object store.
	var mu sync.Mutex
	var stored []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			stored, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			_, _ = w.Write(stored)
		}
	}))
	defer srv.Close()

	opts := snapshot.ObjectStoreOptions{BearerToken: "s3-tok", HTTPClient: srv.Client()}
	if err := snapshot.UploadObject(ctx, srv.URL+"/backups/ops-delta.ndjson", buf.Bytes(), opts); err != nil {
		t.Fatalf("UploadObject: %v", err)
	}
	got, err := snapshot.DownloadObject(ctx, srv.URL+"/backups/ops-delta.ndjson", opts)
	if err != nil || !bytes.Equal(got, buf.Bytes()) {
		t.Fatalf("DownloadObject mismatch: err=%v len=%d want=%d", err, len(got), buf.Len())
	}
}
