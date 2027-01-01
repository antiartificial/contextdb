package client

import (
	"strings"
	"testing"
)

func TestExplicitBackendModesFailClosed(t *testing.T) {
	for _, opts := range []Options{
		{Mode: ModeStandard},
		{Mode: ModeStandard, DSN: "  "},
		{Mode: ModeScaled},
		{Mode: ModeScaled, DSN: "  "},
	} {
		db, err := Open(opts)
		if err == nil {
			db.Close()
			t.Fatalf("mode %q unexpectedly opened", opts.Mode)
		}
	}
	// ModeScaled with a DSN attempts a real Postgres connection rather than
	// returning an unsupported-mode stub error.
	if db, err := Open(Options{Mode: ModeScaled, DSN: "postgres://invalid-host-contextdb:1/db", ConnectTimeout: 100_000_000}); err == nil {
		db.Close()
		t.Fatal("expected unreachable Postgres DSN to fail")
	} else if strings.Contains(err.Error(), "not supported") {
		t.Fatalf("ModeScaled should be active, got: %v", err)
	}
}

func TestEffectiveEmbeddedBackends(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		db, err := Open(Options{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		info := db.Backends()
		if info.Mode != ModeEmbedded || info.Persistent != (dir != "") {
			t.Fatalf("unexpected backends: %+v", info)
		}
		if strings.Contains(info.Graph, dir) && dir != "" {
			t.Fatal("backend metadata exposes data path")
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
