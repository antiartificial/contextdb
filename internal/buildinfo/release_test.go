package buildinfo

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestReleaseMetadataMatchesImplementation(t *testing.T) {
	for _, path := range []string{"../../package.json", "../../sdk/typescript/package.json"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var manifest struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(b, &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.Version != Version {
			t.Fatalf("%s version %s, build %s", path, manifest.Version, Version)
		}
	}
	b, err := os.ReadFile("../../sdk/python/pyproject.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "version = \""+Version+"\"") {
		t.Fatal("Python pyproject.toml version differs from build")
	}
	b, err = os.ReadFile("../../sdk/python/contextdb/__init__.py")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "__version__ = \""+Version+"\"") {
		t.Fatal("Python __init__.py __version__ differs from build")
	}
	b, err = os.ReadFile("../../deploy/helm/contextdb/Chart.yaml")
	if err != nil {
		t.Fatal(err)
	}
	chartText := string(b)
	if !strings.Contains(chartText, "version: "+Version) || !strings.Contains(chartText, "appVersion: \""+Version+"\"") {
		t.Fatalf("Helm Chart.yaml version/appVersion differs from build %s", Version)
	}
	b, err = os.ReadFile("../../docs/release-health.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		var minor int
		if _, err := fmt.Sscanf(line, "| v0.%d.0 |", &minor); err == nil && minor >= 109 && minor <= 122 {
			t.Fatal("unverified historical proposals must not be certified by release health")
		}
	}
}
