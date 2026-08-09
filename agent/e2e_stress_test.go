package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// TestE2E_ToolCallChain verifies the agent can chain multiple tool calls in a
// single turn (the model calls one tool, gets a result, then calls another).
func TestE2E_ToolCallChain(t *testing.T) {
	// A stateful calculator that accumulates a running total across calls.
	var total int
	add := AgentTool{
		Name:        "add",
		Label:       "Add",
		Description: "Add a number to the running total and return the new total",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"value": map[string]any{"type": "integer", "description": "Number to add"},
			},
			"required": []any{"value"},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			v := 0
			if f, ok := params["value"].(float64); ok {
				v = int(f)
			}
			total += v
			return AgentToolResult{
				Content: []ContentBlock{TextBlock(fmt.Sprintf("total is now %d", total))},
				Details: map[string]any{"total": total},
			}, nil
		},
	}
	multiply := AgentTool{
		Name:        "multiply",
		Label:       "Multiply",
		Description: "Multiply the running total by a number and return the new total",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"factor": map[string]any{"type": "integer", "description": "Factor to multiply by"},
			},
			"required": []any{"factor"},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error) {
			f := 1
			if v, ok := params["factor"].(float64); ok {
				f = int(v)
			}
			total *= f
			return AgentToolResult{
				Content: []ContentBlock{TextBlock(fmt.Sprintf("total is now %d", total))},
				Details: map[string]any{"total": total},
			}, nil
		},
	}

	a := newRealAgent(t, "You are a helpful assistant. Use the add and multiply tools to compute results.", []AgentTool{add, multiply})

	var toolCalls []string
	a.Subscribe(func(event AgentEvent, ctx context.Context) error {
		if event.Type == EventToolExecutionStart {
			toolCalls = append(toolCalls, event.ToolName)
		}
		return nil
	})

	// Ask for a multi-step computation: 5 + 3 = 8, then 8 * 2 = 16.
	if err := a.Prompt(context.Background(), "Use the add tool to add 5, then add 3, then use the multiply tool to multiply by 2. What is the final total?"); err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	waitForIdle(t, a)

	if len(toolCalls) < 2 {
		t.Fatalf("expected at least 2 tool calls in the chain, got %v", toolCalls)
	}
	text := collectText(a.State().Messages)
	if !strings.Contains(text, "16") {
		t.Errorf("expected final total 16, got %q", text)
	}
}

// TestE2E_MultiTurn_20Plus verifies the agent maintains context across 20+
// turns. Each turn appends a fact and asks the model to recall the running
// count, exercising long-context continuity.
func TestE2E_MultiTurn_20Plus(t *testing.T) {
	a := newRealAgent(t, "You are a helpful assistant. Track a running count. Each turn I will tell you a number to add. After each turn, reply with the current running total as a single number.", nil)

	const turns = 22
	expected := 0
	for i := 1; i <= turns; i++ {
		// Alternate small numbers to keep the total predictable.
		delta := (i % 5) + 1
		expected += delta
		prompt := fmt.Sprintf("Add %d to the running total. Reply with only the current total.", delta)
		if err := a.Prompt(context.Background(), prompt); err != nil {
			t.Fatalf("turn %d prompt failed: %v", i, err)
		}
		waitForIdle(t, a)

		// Verify the model's answer matches the expected running total.
		text := collectText(a.State().Messages)
		if !strings.Contains(text, fmt.Sprintf("%d", expected)) {
			t.Errorf("turn %d: expected running total %d, got %q", i, expected, text)
		}
	}

	// Final verification: the transcript has 22 user + 22 assistant messages.
	userCount := 0
	assistantCount := 0
	for _, m := range a.State().Messages {
		switch m.Role {
		case RoleUser:
			userCount++
		case RoleAssistant:
			assistantCount++
		}
	}
	if userCount < turns {
		t.Errorf("expected at least %d user messages, got %d", turns, userCount)
	}
	if assistantCount < turns {
		t.Errorf("expected at least %d assistant messages, got %d", turns, assistantCount)
	}
}
