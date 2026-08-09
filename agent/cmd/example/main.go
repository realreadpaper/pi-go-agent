// Command example demonstrates using the Go agent with an OpenAI-compatible
// chat completions endpoint (e.g. the opencode_go provider).
//
// It reads the model and API key from config.yaml in the package directory.
//
// Usage:
//
//	go run ./cmd/example "What is 2+2?"
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	agent "github.com/earendil-works/pi/go/agent"
)

func main() {
	prompt := "Say exactly: ok"
	if len(os.Args) > 1 {
		prompt = os.Args[1]
	}

	// Load the real config file (model + api_key).
	configPath := filepath.Join("..", "..", "config.yaml")
	cfg, err := agent.LoadConfig(configPath)
	if err != nil {
		// Fall back to the package-local config when run from elsewhere.
		cfg, err = agent.LoadConfig("config.yaml")
		if err != nil {
			fmt.Fprintf(os.Stderr, "load config: %v\n", err)
			os.Exit(1)
		}
	}

	model := cfg.AI.ToModel()
	streamOptions := cfg.AI.StreamOptions()

	// A simple tool the model can call.
	getTime := agent.AgentTool{
		Name:        "get_current_time",
		Label:       "Get Current Time",
		Description: "Get the current time in ISO 8601 format",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate agent.AgentToolUpdateCallback) (agent.AgentToolResult, error) {
			return agent.AgentToolResult{
				Content: []agent.ContentBlock{agent.TextBlock("2026-08-09T12:00:00Z")},
				Details: map[string]any{},
			}, nil
		},
	}

	a := agent.NewAgent(agent.AgentOptions{
		InitialState: &agent.AgentState{
			SystemPrompt: "You are a helpful assistant.",
			Model:        model,
			Tools:        []agent.AgentTool{getTime},
		},
		StreamFn:      agent.OpenAIChatCompletionsStreamFn(),
		StreamOptions: streamOptions,
	})

	a.Subscribe(func(event agent.AgentEvent, ctx context.Context) error {
		switch event.Type {
		case agent.EventMessageUpdate:
			if event.AssistantEvent != nil && event.AssistantEvent.Type == agent.AssistantEventTextDelta {
				fmt.Print(event.AssistantEvent.Delta)
			}
		case agent.EventToolExecutionStart:
			fmt.Printf("\n[tool] %s(%s)\n", event.ToolName, string(mustJSON(event.Args)))
		case agent.EventToolExecutionEnd:
			fmt.Printf("[tool result] %v\n", event.Result)
		}
		return nil
	})

	if err := a.Prompt(context.Background(), prompt); err != nil {
		fmt.Fprintf(os.Stderr, "prompt failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	fmt.Println("--- transcript ---")
	for _, m := range a.State().Messages {
		fmt.Printf("[%s] %s\n", m.Role, string(m.Content))
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
