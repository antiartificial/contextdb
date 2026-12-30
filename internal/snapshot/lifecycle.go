package snapshot

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ArtifactCounts summarizes record totals in an exported NDJSON snapshot.
type ArtifactCounts struct {
	Lines   int `json:"lines"`
	Nodes   int `json:"nodes"`
	Edges   int `json:"edges"`
	Sources int `json:"sources"`
	Vectors int `json:"vectors,omitempty"`
	Events  int `json:"events,omitempty"`
}

// CountArtifactRecords parses an NDJSON snapshot payload and counts each record type.
func CountArtifactRecords(data []byte) (ArtifactCounts, error) {
	var counts ArtifactCounts
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return ArtifactCounts{}, fmt.Errorf("parse snapshot record: %w", err)
		}
		counts.Lines++
		switch rec.Type {
		case "node":
			counts.Nodes++
		case "edge":
			counts.Edges++
		case "source":
			counts.Sources++
		case "vector":
			counts.Vectors++
		case "event":
			counts.Events++
		}
	}
	if err := scanner.Err(); err != nil {
		return ArtifactCounts{}, err
	}
	return counts, nil
}

// FileSHA256 computes the lowercase hex SHA-256 digest and byte size of path.
func FileSHA256(path string) (string, int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), int64(len(data)), nil
}

// ResolveRelativePath resolves target relative to baseDir when target is not absolute.
func ResolveRelativePath(baseDir, target string) string {
	target = strings.TrimSpace(target)
	if target == "" || filepath.IsAbs(target) || baseDir == "" {
		return target
	}
	return filepath.Clean(filepath.Join(baseDir, target))
}
