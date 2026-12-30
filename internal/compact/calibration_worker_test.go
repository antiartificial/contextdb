package compact

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/store"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestCalibrationWorkerReducesBrierAndECEOnOverconfidentOutcomes(t *testing.T) {
	ctx := context.Background()
	evlog := memstore.NewEventLog()
	kv := memstore.NewKVStore()

	// Seed 40 systematically overconfident predictions:
	// - 20 high-confidence (0.95) claims where 60% are actually true (12 validate, 8 refute)
	// - 20 medium-confidence (0.85) claims where only 20% are actually true (4 validate, 16 refute)
	base := time.Now().UTC().Add(-time.Hour)
	seq := 0
	appendOutcome := func(pred float64, action string) {
		seq++
		raw, _ := json.Marshal(map[string]any{
			"action":               action,
			"predicted_confidence": pred,
		})
		_ = evlog.Append(ctx, store.Event{
			ID:        uuid.New(),
			Namespace: "cal-ns",
			Type:      store.EventType("feedback"),
			Payload:   raw,
			TxTime:    base.Add(time.Duration(seq) * time.Second),
		})
	}
	for i := 0; i < 12; i++ {
		appendOutcome(0.95, "validate")
	}
	for i := 0; i < 8; i++ {
		appendOutcome(0.95, "refute")
	}
	for i := 0; i < 4; i++ {
		appendOutcome(0.85, "validate")
	}
	for i := 0; i < 16; i++ {
		appendOutcome(0.85, "refute")
	}

	worker := NewCalibrationWorker(evlog, kv, 10, nil)
	snap, err := worker.FitNamespace(ctx, "cal-ns")
	if err != nil {
		t.Fatalf("FitNamespace: %v", err)
	}
	if snap.SampleCount != 40 {
		t.Fatalf("SampleCount = %d, want 40", snap.SampleCount)
	}
	if !(snap.PostBrierScore < snap.PreBrierScore) {
		t.Fatalf("expected PostBrier (%.4f) < PreBrier (%.4f)", snap.PostBrierScore, snap.PreBrierScore)
	}
	if !(snap.PostECE < snap.PreECE) {
		t.Fatalf("expected PostECE (%.4f) < PreECE (%.4f)", snap.PostECE, snap.PreECE)
	}

	loaded, err := LoadCalibrationSnapshot(ctx, kv, "cal-ns")
	if err != nil || loaded == nil || loaded.SampleCount != 40 {
		t.Fatalf("LoadCalibrationSnapshot failed: err=%v loaded=%+v", err, loaded)
	}
	t.Logf("Calibration improved Brier %.4f -> %.4f, ECE %.4f -> %.4f",
		snap.PreBrierScore, snap.PostBrierScore, snap.PreECE, snap.PostECE)
}
