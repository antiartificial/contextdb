package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestShellSessionCommands(t *testing.T) {
	db, err := client.Open(client.Options{Mode: client.ModeEmbedded})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	script := strings.Join([]string{
		"help",
		"use ops",
		"write runbook | Canary rollout lasts 15 minutes",
		"query search \"Canary\" | top 3",
		"audit",
		"exit",
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := runShellSession(context.Background(), db, "default", namespace.ModeBeliefSystem, strings.NewReader(script), &out); err != nil {
		t.Fatalf("shell session: %v", err)
	}
	got := out.String()
	for _, want := range []string{"active namespace set to ops", "admitted=true", "Canary rollout lasts 15 minutes", `"valid": true`, "bye"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in shell output:\n%s", want, got)
		}
	}
}
