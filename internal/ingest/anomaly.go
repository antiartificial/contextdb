package ingest

import (
	"sync"
	"time"
)

const maxRecordedAnomalySignals = 1000

// AnomalySignal represents an anomalous pattern detected during ingestion.
type AnomalySignal struct {
	Namespace  string
	Type       string // "rate_spike", "confidence_drop", "source_burst"
	Message    string
	Severity   float64 // 0-1
	DetectedAt time.Time
}

// WriteRateDetector monitors ingestion write rates per source for anomalies.
type WriteRateDetector struct {
	mu          sync.Mutex
	sourceRates map[string]int64
	lastReset   time.Time
	signals     []AnomalySignal
}

// NewWriteRateDetector creates a write-rate anomaly detector.
func NewWriteRateDetector() *WriteRateDetector {
	return &WriteRateDetector{
		sourceRates: make(map[string]int64),
		lastReset:   time.Now(),
	}
}

// RecordWrite records a write from a source and checks for anomalies.
// Returns a non-nil AnomalySignal when a source_burst pattern is detected.
func (d *WriteRateDetector) RecordWrite(ns, sourceID string) *AnomalySignal {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := time.Now()
	if now.Sub(d.lastReset) > time.Second {
		d.sourceRates = make(map[string]int64)
		d.lastReset = now
	}

	key := ns + ":" + sourceID
	d.sourceRates[key]++
	rate := d.sourceRates[key]

	if rate > 50 {
		sig := &AnomalySignal{
			Namespace:  ns,
			Type:       "source_burst",
			Message:    "source " + sourceID + " writing at elevated rate",
			Severity:   min(float64(rate)/100.0, 1.0),
			DetectedAt: now,
		}
		if len(d.signals) >= maxRecordedAnomalySignals {
			d.signals = d.signals[1:]
		}
		d.signals = append(d.signals, *sig)
		return sig
	}
	return nil
}

// Signals returns a copy of recorded anomaly signals.
func (d *WriteRateDetector) Signals() []AnomalySignal {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]AnomalySignal, len(d.signals))
	copy(out, d.signals)
	return out
}
