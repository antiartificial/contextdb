package extract

import (
	"strings"
	"testing"
)

func TestChunkDocumentTracksOffsetsPagesAndSections(t *testing.T) {
	doc := "# Deployment Policy\nCanary rollouts run for 15 minutes before full traffic shift.\nAll releases require signed checksums.\f\n# Incident Response\nPage the on-call SRE within 5 minutes of error budget burn.\n"
	chunks := ChunkDocument(doc, ChunkOptions{MaxChars: 110, OverlapChars: 20, DocumentID: "handbook-v1"})
	if len(chunks) < 2 {
		t.Fatalf("expected at least 2 chunks across sections, got %d", len(chunks))
	}
	if chunks[0].Section != "Deployment Policy" || chunks[0].Page != 1 {
		t.Fatalf("unexpected first chunk metadata: %+v", chunks[0])
	}
	last := chunks[len(chunks)-1]
	if last.Section != "Incident Response" || last.Page != 2 || last.EndOffset <= last.StartOffset {
		t.Fatalf("unexpected last chunk metadata: %+v", last)
	}
	if !strings.Contains(last.Text, "on-call SRE") {
		t.Fatalf("missing expected content in last chunk: %q", last.Text)
	}
}
