# pi/go/agent

A Go port of `@earendil-works/pi-agent-core` — a stateful agent with tool
execution and event streaming, built on an OpenAI-compatible chat completions
provider.

This is a standalone Go module. Other Go projects can import it directly:

```go
import agent "github.com/earendil-works/pi/go/agent"
```

## Configuration

The agent reads the model and API key from a YAML config file. The package
ships a `config.yaml` with the `opencode_go` provider:

```yaml
ai:
  provider: opencode_go
  base_url: https://opencode.ai/zen/go/v1
  api_key: sk-...
  model: deepseek-v4-flash
```

Load it in your program:

```go
cfg, err := agent.LoadConfig("config.yaml")
if err != nil {
	panic(err)
}

model := cfg.AI.ToModel()          // Model built from base_url + model
streamOptions := cfg.AI.StreamOptions() // StreamOptions with the api_key
```

## Quick Start

```go
package main

import (
	"context"
	"fmt"

	agent "github.com/earendil-works/pi/go/agent"
)

func main() {
	model := agent.Model{
		ID:        "deepseek-v4-flash",
		Name:      "DeepSeek V4 Flash",
		API:       "openai-completions",
		Provider:  "opencode-go",
		BaseURL:   "https://opencode.ai/zen/go/v1",
		Reasoning: true,
	}

	a := agent.NewAgent(agent.AgentOptions{
		InitialState: &agent.AgentState{
			SystemPrompt: "You are a helpful assistant.",
			Model:        model,
		},
		StreamFn: agent.OpenAIChatCompletionsStreamFn(),
		StreamOptions: &agent.StreamOptions{APIKey: "sk-..."},
	})

	a.Subscribe(func(event agent.AgentEvent, ctx context.Context) error {
		if event.Type == agent.EventMessageUpdate &&
			event.AssistantEvent != nil &&
			event.AssistantEvent.Type == agent.AssistantEventTextDelta {
			fmt.Print(event.AssistantEvent.Delta)
		}
		return nil
	})

	if err := a.Prompt(context.Background(), "Hello!"); err != nil {
		panic(err)
	}
}
```

## Tools

Define tools with a JSON Schema `Parameters` map and an `Execute` function.
Throw an error on failure instead of returning error text as content.

```go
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

a.State().Tools = []agent.AgentTool{getTime}
```

## Events

The agent emits lifecycle events for UI updates:

| Event | Description |
|-------|-------------|
| `agent_start` | Agent begins processing |
| `agent_end` | Final event for the run |
| `turn_start` | New turn begins |
| `turn_end` | Turn completes with assistant message and tool results |
| `message_start` | Any message begins |
| `message_update` | Assistant only; includes streaming delta |
| `message_end` | Message completes |
| `tool_execution_start` | Tool begins |
| `tool_execution_update` | Tool streams progress |
| `tool_execution_end` | Tool completes |

## Steering and Follow-up

```go
a.Steer(agent.UserMsg("Stop! Do this instead."))
a.FollowUp(agent.UserMsg("Also summarize the result."))
a.ClearAllQueues()
```

## Proxy

For apps that route LLM calls through a server:

```go
stream := agent.StreamProxy(model, llmContext, agent.ProxyStreamOptions{
	AuthToken: "token",
	ProxyURL:  "https://your-server.com",
})
```

## Run the example

The example reads the model and API key from `config.yaml`:

```bash
go run ./cmd/example "What is 2+2?"
```

## License

MIT
