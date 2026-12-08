package api

import (
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOpenAPISpecParsesAndMatchesVersion(t *testing.T) {
	var doc struct {
		Info struct {
			Version string `yaml:"version"`
		} `yaml:"info"`
		Paths map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(openapiSpec, &doc); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	if doc.Info.Version != Version {
		t.Fatalf("openapi version=%q want %q", doc.Info.Version, Version)
	}
	for _, path := range []string{"/live/markets", "/live/refresh", "/live/session", "/signals/summary", "/signals/history"} {
		if _, ok := doc.Paths[path]; !ok {
			t.Fatalf("openapi spec is missing %s", path)
		}
	}
}
