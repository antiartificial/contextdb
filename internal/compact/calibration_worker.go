package compact

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
)

const calibrationKVKeyPrefix = "calibration:latest:"

// CalibrationSnapshot persists a fitted Platt calibration model and accuracy
// metrics (before vs after calibration) for a namespace.
type CalibrationSnapshot struct {
	Namespace      string              `json:"namespace"`
	Fitted         bool                `json:"fitted"`
	FittedAt       time.Time           `json:"fitted_at"`
	SampleCount    int                 `json:"sample_count"`
	PreBrierScore  float64             `json:"pre_brier_score"`
	PostBrierScore float64             `json:"post_brier_score"`
	PreECE         float64             `json:"pre_ece"`
	PostECE        float64             `json:"post_ece"`
	Scaler         observe.PlattScaler `json:"scaler"`
}

// CalibrationWorker fits Platt scaling curves from durable validate/refute
// feedback events in EventLog and stores the latest curve per namespace in KVStore.
type CalibrationWorker struct {
	log        store.EventLog
	kv         store.KVStore
	minSamples int
	logger     *slog.Logger
}

// NewCalibrationWorker creates a calibration worker backed by EventLog and KVStore.
func NewCalibrationWorker(evlog store.EventLog, kv store.KVStore, minSamples int, logger *slog.Logger) *CalibrationWorker {
	if minSamples <= 0 {
		minSamples = 10
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &CalibrationWorker{
		log:        evlog,
		kv:         kv,
		minSamples: minSamples,
		logger:     logger,
	}
}

// FitNamespace collects validate/refute feedback outcomes from EventLog, fits
// a PlattScaler, computes pre/post Brier and ECE metrics, and stores the snapshot.
func (w *CalibrationWorker) FitNamespace(ctx context.Context, ns string) (*CalibrationSnapshot, error) {
	if w.log == nil {
		return nil, fmt.Errorf("calibration worker requires an EventLog")
	}
	events, err := w.log.SinceAll(ctx, ns, time.Time{})
	if err != nil {
		return nil, fmt.Errorf("load feedback events for calibration: %w", err)
	}

	var outcomes []observe.PredictionOutcome
	for _, ev := range events {
		if len(ev.Payload) == 0 {
			continue
		}
		var payload struct {
			Action               string  `json:"action"`
			Confidence           float64 `json:"confidence"`
			PriorConfidence      float64 `json:"prior_confidence"`
			PreviousConfidence   float64 `json:"previous_confidence"`
			PredictedConfidence  float64 `json:"predicted_confidence"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			continue
		}
		var actual float64
		switch payload.Action {
		case "validate":
			actual = 1.0
		case "refute":
			actual = 0.0
		default:
			continue
		}
		pred := payload.PredictedConfidence
		if pred <= 0 {
			pred = payload.PriorConfidence
		}
		if pred <= 0 {
			pred = payload.PreviousConfidence
		}
		if pred <= 0 {
			pred = payload.Confidence
		}
		if pred <= 0 || pred > 1 {
			continue
		}
		outcomes = append(outcomes, observe.PredictionOutcome{
			Predicted: pred,
			Actual:    actual,
		})
	}

	snap := &CalibrationSnapshot{
		Namespace:   ns,
		FittedAt:    time.Now().UTC(),
		SampleCount: len(outcomes),
	}
	if len(outcomes) > 0 {
		snap.PreBrierScore = observe.BrierScore(outcomes)
		snap.PreECE = observe.ExpectedCalibrationError(outcomes, 10)
	}

	var scaler observe.PlattScaler
	scaler.Fit(outcomes, w.minSamples)
	snap.Scaler = scaler
	snap.Fitted = scaler.Fitted

	if len(outcomes) > 0 {
		calibrated := make([]observe.PredictionOutcome, len(outcomes))
		for i, o := range outcomes {
			calibrated[i] = observe.PredictionOutcome{
				Predicted: scaler.Calibrate(o.Predicted),
				Actual:    o.Actual,
			}
		}
		snap.PostBrierScore = observe.BrierScore(calibrated)
		snap.PostECE = observe.ExpectedCalibrationError(calibrated, 10)
	}

	if w.kv != nil {
		raw, err := json.Marshal(snap)
		if err != nil {
			return nil, fmt.Errorf("marshal calibration snapshot: %w", err)
		}
		if err := w.kv.Set(ctx, calibrationKVKeyPrefix+ns, raw, 0); err != nil {
			return nil, fmt.Errorf("persist calibration snapshot: %w", err)
		}
	}
	return snap, nil
}

// LoadCalibrationSnapshot retrieves the latest fitted calibration snapshot for ns.
func LoadCalibrationSnapshot(ctx context.Context, kv store.KVStore, ns string) (*CalibrationSnapshot, error) {
	if kv == nil {
		return nil, nil
	}
	raw, err := kv.Get(ctx, calibrationKVKeyPrefix+ns)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var snap CalibrationSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}
