package harness

import (
	"encoding/json"
	"testing"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

func TestHarnessEventBus(t *testing.T) {
	bus := NewHarnessEventBus()
	var received []string
	unsub := bus.On(HarnessEventRunStart, func(event HarnessEvent) {
		received = append(received, event.RunID)
	})
	bus.Emit(HarnessEvent{Type: HarnessEventRunStart, Lane: "main", RunID: "r1"})
	if len(received) != 1 || received[0] != "r1" {
		t.Fatalf("expected 1 event r1, got %v", received)
	}
	unsub()
	bus.Emit(HarnessEvent{Type: HarnessEventRunStart, Lane: "main", RunID: "r2"})
	if len(received) != 1 {
		t.Fatalf("expected no events after unsubscribe, got %v", received)
	}
}

func TestAgentHarness_Prompt(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, err := repo.Create(session.SessionCreateOptions{ID: "s1"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	h := NewAgentHarness(AgentHarnessOptions{
		Session: sess,
		Model:   agent.Model{ID: "m1", API: "openai-completions", Provider: "opencode-go"},
	})

	lane, err := h.Lane("main")
	if err != nil {
		t.Fatalf("Lane failed: %v", err)
	}
	result, err := lane.Prompt("hello")
	if err != nil {
		t.Fatalf("Prompt failed: %v", err)
	}
	if result.Kind != "completed" {
		t.Errorf("expected completed, got %q", result.Kind)
	}
	if result.FinalEntryID == "" {
		t.Errorf("expected non-empty final entry id")
	}

	// Verify the message was persisted.
	entries, _ := sess.FindEntries(session.EntryQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
}

func TestAgentHarness_Lanes(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, _ := repo.Create(session.SessionCreateOptions{ID: "s1"})
	h := NewAgentHarness(AgentHarnessOptions{Session: sess, Model: agent.Model{ID: "m1"}})

	// Create a lane.
	_, err := h.CreateLane("work", "")
	if err != nil {
		t.Fatalf("CreateLane failed: %v", err)
	}
	lanes, _ := h.Lanes()
	if len(lanes) != 2 {
		t.Fatalf("expected 2 lanes, got %d", len(lanes))
	}

	// Duplicate lane.
	if _, err := h.CreateLane("work", ""); err == nil {
		t.Fatalf("expected error for duplicate lane")
	}
}

func TestAgentHarness_ModelAndTools(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, _ := repo.Create(session.SessionCreateOptions{ID: "s1"})
	h := NewAgentHarness(AgentHarnessOptions{Session: sess, Model: agent.Model{ID: "m1"}})

	model, _ := h.GetModel()
	if model.ID != "m1" {
		t.Errorf("expected model m1, got %q", model.ID)
	}

	tool := HarnessTool{AgentTool: agent.AgentTool{Name: "read", Label: "read"}}
	if err := h.SetTools([]HarnessTool{tool}, nil); err != nil {
		t.Fatalf("SetTools failed: %v", err)
	}
	tools, _ := h.GetTools()
	if len(tools) != 1 || tools[0].Name != "read" {
		t.Fatalf("expected 1 tool read, got %v", tools)
	}
	active, _ := h.GetActiveTools()
	if len(active) != 1 || active[0] != "read" {
		t.Fatalf("expected active tool read, got %v", active)
	}
}

func TestValidateRecordLog(t *testing.T) {
	// Valid: one open operation.
	op := &session.OperationStartedRecord{
		RecordBase: session.RecordBase{ID: "r1", Seq: 1, Lane: "main", Timestamp: 1},
		Type:       "operation_started", Intent: session.Intent{Kind: "run"},
	}
	err := ValidateRecordLog(RecordLogSlice{Lane: "main", OpenOperations: []*session.OperationStartedRecord{op}})
	if err != nil {
		t.Fatalf("expected valid, got %v", err)
	}

	// Invalid: two open operations.
	err = ValidateRecordLog(RecordLogSlice{Lane: "main", OpenOperations: []*session.OperationStartedRecord{op, op}})
	if err == nil {
		t.Fatalf("expected corruption for multiple open operations")
	}
}

var _ = json.RawMessage{}
