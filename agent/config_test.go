package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `ai:
  provider: opencode_go
  base_url: https://opencode.ai/zen/go/v1
  api_key: sk-test-key
  model: deepseek-v4-flash
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.AI.Provider != "opencode_go" {
		t.Errorf("expected provider opencode_go, got %q", cfg.AI.Provider)
	}
	if cfg.AI.BaseURL != "https://opencode.ai/zen/go/v1" {
		t.Errorf("unexpected base_url %q", cfg.AI.BaseURL)
	}
	if cfg.AI.APIKey != "sk-test-key" {
		t.Errorf("unexpected api_key %q", cfg.AI.APIKey)
	}
	if cfg.AI.Model != "deepseek-v4-flash" {
		t.Errorf("unexpected model %q", cfg.AI.Model)
	}

	model := cfg.AI.ToModel()
	if model.ID != "deepseek-v4-flash" {
		t.Errorf("unexpected model id %q", model.ID)
	}
	if model.BaseURL != "https://opencode.ai/zen/go/v1" {
		t.Errorf("unexpected model base url %q", model.BaseURL)
	}
	if model.API != "openai-completions" {
		t.Errorf("unexpected model api %q", model.API)
	}

	opts := cfg.AI.StreamOptions()
	if opts.APIKey != "sk-test-key" {
		t.Errorf("unexpected stream api key %q", opts.APIKey)
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Errorf("expected error for missing config file")
	}
}
