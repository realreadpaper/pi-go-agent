package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// mockCompletionsServer returns an httptest server that serves OpenAI-compatible
// chat completions. It returns a tool call on the first request and a final
// text answer on the second.
func mockCompletionsServer(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	requestCount := 0

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req["model"] != "deepseek-v4-flash" {
			http.Error(w, "unexpected model", http.StatusBadRequest)
			return
		}

		mu.Lock()
		requestCount++
		count := requestCount
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)

		if count == 1 {
			// First request: emit a tool call for get_current_time
			writeSSE(w, flusher, map[string]any{
				"id": "chunk-1", "model": "deepseek-v4-flash",
				"choices": []map[string]any{{
					"delta": map[string]any{
						"tool_calls": []map[string]any{{
							"index": 0, "id": "call_1", "type": "function",
							"function": map[string]any{"name": "get_current_time", "arguments": "{}"},
						}},
					},
				}},
			})
			writeSSE(w, flusher, map[string]any{
				"id": "chunk-2", "model": "deepseek-v4-flash",
				"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": "tool_calls"}},
			})
			writeSSE(w, flusher, map[string]any{"id": "chunk-3", "model": "deepseek-v4-flash", "choices": []map[string]any{}})
			writeSSE(w, flusher, map[string]any{"id": "chunk-4", "model": "deepseek-v4-flash", "choices": []map[string]any{}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5}})
			writeSSE(w, flusher, "[DONE]")
			return
		}

		// Second request: emit a text answer
		writeSSE(w, flusher, map[string]any{
			"id": "chunk-5", "model": "deepseek-v4-flash",
			"choices": []map[string]any{{"delta": map[string]any{"content": "The time is 12:00."}}},
		})
		writeSSE(w, flusher, map[string]any{
			"id": "chunk-6", "model": "deepseek-v4-flash",
			"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": "stop"}},
		})
		writeSSE(w, flusher, map[string]any{"id": "chunk-7", "model": "deepseek-v4-flash", "choices": []map[string]any{}, "usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 8}})
		writeSSE(w, flusher, "[DONE]")
	})

	return httptest.NewServer(handler)
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, data any) {
	b, _ := json.Marshal(data)
	w.Write([]byte("data: " + string(b) + "\n\n"))
	if flusher != nil {
		flusher.Flush()
	}
}

func TestAgentLoopWithToolCall(t *testing.T) {
	server := mockCompletionsServer(t)
	defer server.Close()

	model := Model{
		ID: "deepseek-v4-flash", Name: "DeepSeek V4 Flash", API: "openai-completions",
		Provider: "opencode-go", BaseURL: server.URL, Reasoning: true,
	}

	tool := AgentTool{
		Name: "get_current_time", Label: "Get Current Time", Description: "Get the current time",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			return AgentToolResult{Content: []ContentBlock{TextBlock("12:00")}, Details: map[string]any{}}, nil
		},
	}

	agent := NewAgent(AgentOptions{
		InitialState: &AgentState{
			SystemPrompt: "You are helpful.",
			Model:        model,
			Tools:        []AgentTool{tool},
		},
		StreamFn:      OpenAIChatCompletionsStreamFn(),
		StreamOptions: &StreamOptions{APIKey: "test-key"},
	})

	var events []string
	agent.Subscribe(func(event AgentEvent, ctx context.Context) error {
		events = append(events, event.Type)
		return nil
	})

	if err := agent.Prompt(context.Background(), "What time is it?"); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}

	// Verify the transcript contains the user message, assistant tool call, tool result, and final answer.
	var hasToolResult bool
	var hasFinalText bool
	for _, m := range agent.State().Messages {
		if m.Role == RoleToolResult {
			hasToolResult = true
		}
		if m.Role == RoleAssistant {
			var blocks []ContentBlock
			_ = json.Unmarshal(m.Content, &blocks)
			for _, b := range blocks {
				if b.Type == ContentText && strings.Contains(b.Text, "12:00") {
					hasFinalText = true
				}
			}
		}
	}
	if !hasToolResult {
		t.Errorf("expected a tool result message in transcript")
	}
	if !hasFinalText {
		t.Errorf("expected final text answer in transcript")
	}

	// Verify event sequence includes tool execution and agent_end.
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, EventToolExecutionStart) {
		t.Errorf("expected tool_execution_start event, got: %s", joined)
	}
	if !strings.Contains(joined, EventAgentEnd) {
		t.Errorf("expected agent_end event, got: %s", joined)
	}
}

func TestValidateToolArguments(t *testing.T) {
	tool := AgentTool{
		Name: "read_file",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":  map[string]any{"type": "string"},
				"lines": map[string]any{"type": "integer"},
			},
			"required": []any{"path"},
		},
	}

	// Missing required property should fail.
	if _, err := validateToolArguments(tool, map[string]any{}); err == nil {
		t.Errorf("expected validation error for missing required property")
	}

	// String-to-integer coercion should succeed.
	args, err := validateToolArguments(tool, map[string]any{"path": "/tmp/x", "lines": "5"})
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if args["lines"] != float64(5) {
		t.Errorf("expected lines coerced to 5, got %v", args["lines"])
	}
}
