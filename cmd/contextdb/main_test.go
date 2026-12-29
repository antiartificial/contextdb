package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
)

func TestParseUUIDList(t *testing.T) {
	is := is.New(t)

	ids, err := parseUUIDList("550e8400-e29b-41d4-a716-446655440000,550e8400-e29b-41d4-a716-446655440001")

	is.NoErr(err)
	is.Equal(len(ids), 2)
	is.Equal(ids[0].String(), "550e8400-e29b-41d4-a716-446655440000")
	is.Equal(ids[1].String(), "550e8400-e29b-41d4-a716-446655440001")
}
func TestParseUUIDListRejectsInvalidSeed(t *testing.T) {
	is := is.New(t)

	_, err := parseUUIDList("not-a-uuid")

	is.True(err != nil)
}
func TestVerifyPublicSchemaCatalog(t *testing.T) {
	is := is.New(t)

	report, err := verifyPublicSchemaCatalog(
		filepath.Join("..", "..", "docs", "public", "schemas", "index.json"),
		filepath.Join("..", "..", "docs", "public"),
	)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(len(report.Schemas), 1)
	is.Equal(report.Schemas[0].ID, "retry-fatigue-presets")
	is.True(report.Schemas[0].Exists)
	is.Equal(report.Schemas[0].ActualSchemaID, report.Schemas[0].ExpectedSchemaID)
}
func TestVerifyPublicSchemaCatalogAnnotationsMissingArtifact(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.json")
	is.NoErr(os.WriteFile(indexPath, []byte(`{
  "schema_version": 1,
  "schemas": [
    {
      "id": "missing-schema",
      "href": "/contextdb/schemas/missing.schema.json",
      "json_schema_id": "https://example.test/missing.schema.json",
      "feature": "docs-schema-catalog",
      "owner": "docs",
      "introduced_in": "v0.0.0",
      "cataloged_in": "v0.0.0",
      "status": "stable"
    }
  ]
}`), 0o644))

	report, err := verifyPublicSchemaCatalog(indexPath, dir)
	annotations := buildPublicSchemaCatalogFailureAnnotations(report)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(annotations, "::error file="))
	is.True(strings.Contains(annotations, "title=Schema catalog verification"))
	is.True(strings.Contains(annotations, "schema artifact missing"))
}
func TestNewLoggerFormats(t *testing.T) {
	for _, tc := range []struct {
		format  string
		wantErr bool
	}{
		{"", false},
		{"text", false},
		{"json", false},
		{"JSON", false},
		{"xml", true},
	} {
		l, err := newLogger(tc.format, "info")
		if tc.wantErr {
			if err == nil {
				t.Errorf("newLogger(%q) expected error", tc.format)
			}
			continue
		}
		if err != nil || l == nil {
			t.Errorf("newLogger(%q) unexpected err=%v logger=%v", tc.format, err, l)
		}
	}
}
