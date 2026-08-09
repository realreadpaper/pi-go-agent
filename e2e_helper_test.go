package agent

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

func jsonUnmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// loadRealConfig loads the real config.yaml for end-to-end tests that make
// real API calls. It skips the test when the config is missing or the key is
// a placeholder, so the suite still passes in CI without a key.
func loadRealConfig(t *testing.T) *Config {
	t.Helper()
	cfg, err := LoadConfig("config.yaml")
	if err != nil {
		t.Skipf("config.yaml not available, skipping real-API test: %v", err)
	}
	if cfg.AI.APIKey == "" || cfg.AI.APIKey == "sk-your-key-here" {
		t.Skip("config.yaml has no real API key, skipping real-API test")
	}
	return cfg
}

// newRealAgent builds an Agent wired to the real opencode_go provider.
func newRealAgent(t *testing.T, systemPrompt string, tools []AgentTool) *Agent {
	t.Helper()
	cfg := loadRealConfig(t)
	model := cfg.AI.ToModel()
	return NewAgent(AgentOptions{
		InitialState: &AgentState{
			SystemPrompt: systemPrompt,
			Model:        model,
			Tools:        tools,
		},
		StreamFn:      OpenAIChatCompletionsStreamFn(),
		StreamOptions: cfg.AI.StreamOptions(),
	})
}

// collectText extracts the concatenated assistant text from a transcript.
func collectText(messages []Message) string {
	var out string
	for _, m := range messages {
		if m.Role != RoleAssistant {
			continue
		}
		var blocks []ContentBlock
		_ = jsonUnmarshal(m.Content, &blocks)
		for _, b := range blocks {
			if b.Type == ContentText {
				out += b.Text
			}
		}
	}
	return out
}

// waitForIdle polls until the agent is no longer streaming.
func waitForIdle(t *testing.T, a *Agent) {
	t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		if !a.State().IsStreaming {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("agent did not become idle within timeout")
}

var _ = context.Background
var _ = os.Getenv
