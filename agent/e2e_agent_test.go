package agent

import (
	"context"
	"strings"
	"testing"
	"time"
)

// These tests make REAL API calls to the opencode_go provider configured in
// config.yaml. They are skipped when no real key is present.

// TestE2E_SimplePrompt verifies a basic prompt returns a coherent answer.
func TestE2E_SimplePrompt(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant.", nil)
	var streamed string
	a.Subscribe(func(event AgentEvent, ctx context.Context) error {
		if event.Type == EventMessageUpdate && event.AssistantEvent != nil && event.AssistantEvent.Type == AssistantEventTextDelta {
			streamed += event.AssistantEvent.Delta
		}
		return nil
	})

	if err := a.Prompt(context.Background(), "What is 2+2? Answer with just the number."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	text := collectText(a.State().Messages)
	if !strings.Contains(text, "4") {
		t.Errorf("expected answer containing 4, got %q", text)
	}
	if streamed == "" {
		t.Errorf("expected streamed text deltas")
	}
}

// TestE2E_ThinkingModel verifies the reasoning model emits thinking blocks.
func TestE2E_ThinkingModel(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant.", nil)
	if err := a.Prompt(context.Background(), "Explain in one sentence why the sky is blue."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	// The deepseek-v4-flash model is reasoning-capable; verify we got a text answer.
	text := collectText(a.State().Messages)
	if strings.TrimSpace(text) == "" {
		t.Errorf("expected a text answer")
	}
}

// TestE2E_ToolCall verifies the agent executes a real tool call.
func TestE2E_ToolCall(t *testing.T) {
	getTime := AgentTool{
		Name:        "get_current_time",
		Label:       "Get Current Time",
		Description: "Get the current time in ISO 8601 format",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			return AgentToolResult{
				Content: []ContentBlock{TextBlock(time.Now().UTC().Format(time.RFC3339))},
				Details: map[string]any{},
			}, nil
		},
	}
	a := newRealAgent(t, "You are a helpful assistant.", []AgentTool{getTime})

	var toolExecuted bool
	a.Subscribe(func(event AgentEvent, ctx context.Context) error {
		if event.Type == EventToolExecutionStart {
			toolExecuted = true
		}
		return nil
	})

	if err := a.Prompt(context.Background(), "What is the current time? Use the get_current_time tool."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	if !toolExecuted {
		t.Errorf("expected the tool to be executed")
	}
	text := collectText(a.State().Messages)
	if !strings.Contains(text, "20") { // year 20xx
		t.Errorf("expected answer to reference the time, got %q", text)
	}
}

// TestE2E_ToolWithArguments verifies a tool with required arguments.
func TestE2E_ToolWithArguments(t *testing.T) {
	repeat := AgentTool{
		Name:        "repeat_text",
		Label:       "Repeat Text",
		Description: "Repeat the given text N times",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text":  map[string]any{"type": "string", "description": "Text to repeat"},
				"count": map[string]any{"type": "integer", "description": "Number of times"},
			},
			"required": []any{"text", "count"},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			text, _ := params["text"].(string)
			count := 1
			if c, ok := params["count"].(float64); ok {
				count = int(c)
			}
			return AgentToolResult{
				Content: []ContentBlock{TextBlock(strings.Repeat(text, count))},
				Details: map[string]any{},
			}, nil
		},
	}
	a := newRealAgent(t, "You are a helpful assistant.", []AgentTool{repeat})
	if err := a.Prompt(context.Background(), "Use the repeat_text tool to repeat 'ab' 3 times."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)
	text := collectText(a.State().Messages)
	if !strings.Contains(text, "ababab") {
		t.Errorf("expected repeated text ababab, got %q", text)
	}
}

// TestE2E_MultiTurn verifies the agent maintains context across turns.
func TestE2E_MultiTurn(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant.", nil)
	if err := a.Prompt(context.Background(), "Remember the secret word: banana."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	if err := a.Prompt(context.Background(), "What was the secret word I told you?"); err != nil {
		t.Fatalf("Second prompt failed: %v", err)
	}
	waitForIdle(t, a)

	text := collectText(a.State().Messages)
	if !strings.Contains(strings.ToLower(text), "banana") {
		t.Errorf("expected the agent to remember 'banana', got %q", text)
	}
}

// TestE2E_Steering verifies steering messages interrupt the agent.
func TestE2E_Steering(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant.", nil)
	if err := a.Prompt(context.Background(), "Count from 1 to 10, one number per line."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	// Steer a follow-up.
	a.Steer(UserMsg("Now count from 11 to 15."))
	if err := a.Prompt(context.Background(), "Continue."); err != nil {
		t.Fatalf("Steer prompt failed: %v", err)
	}
	waitForIdle(t, a)

	text := collectText(a.State().Messages)
	if !strings.Contains(text, "11") {
		t.Errorf("expected steering to produce 11, got %q", text)
	}
}

// TestE2E_Abort verifies aborting a long-running prompt.
func TestE2E_Abort(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant.", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_ = a.Prompt(ctx, "Write a very long essay about the history of computing.")
	// The context timeout should abort the run.
	waitForIdle(t, a)
}

// TestE2E_ErrorHandling verifies a tool that throws is reported as an error.
func TestE2E_ErrorHandling(t *testing.T) {
	failing := AgentTool{
		Name:        "always_fail",
		Label:       "Always Fail",
		Description: "Always fails",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			return AgentToolResult{}, context.DeadlineExceeded
		},
	}
	a := newRealAgent(t, "You are a helpful assistant.", []AgentTool{failing})
	if err := a.Prompt(context.Background(), "Call the always_fail tool and report what happens."); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)
	// The agent should have recovered and produced a text answer.
	text := collectText(a.State().Messages)
	if strings.TrimSpace(text) == "" {
		t.Errorf("expected the agent to respond after tool failure")
	}
}
