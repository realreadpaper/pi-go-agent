package session

import (
	"encoding/json"
	"testing"
)

func TestSessionState_AppendMessage(t *testing.T) {
	state := NewSessionState()
	msg := json.RawMessage(`{"role":"user","content":"hello"}`)
	entry := &Entry{Type: "message", ID: "e1", Seq: state.NextSequence(), ParentID: "", Timestamp: 1, Message: msg}
	err := state.ApplyMutation(&SessionMutation{Kind: "entry", Lane: "main", Entry: entry})
	if err != nil {
		t.Fatalf("ApplyMutation failed: %v", err)
	}
	if state.GetStats().MessageCount != 1 {
		t.Errorf("expected 1 message, got %d", state.GetStats().MessageCount)
	}
	leaf, _ := state.RequireLane("main")
	if leaf != "e1" {
		t.Errorf("expected leaf e1, got %q", leaf)
	}
}

func TestSessionState_NonConsecutiveSeq(t *testing.T) {
	state := NewSessionState()
	entry := &Entry{Type: "message", ID: "e1", Seq: 5, ParentID: "", Timestamp: 1}
	err := state.ApplyMutation(&SessionMutation{Kind: "entry", Lane: "main", Entry: entry})
	if err == nil {
		t.Fatalf("expected error for non-consecutive seq")
	}
}

func TestSessionState_FindEntries(t *testing.T) {
	state := NewSessionState()
	var parent string
	for i := 1; i <= 3; i++ {
		entry := &Entry{Type: "message", ID: "e" + string(rune('0'+i)), Seq: state.NextSequence(), ParentID: parent, Timestamp: int64(i)}
		_ = state.ApplyMutation(&SessionMutation{Kind: "entry", Lane: "main", Entry: entry})
		parent = entry.ID
	}
	entries := state.FindEntries(EntryQuery{Order: EntryOrderNewestFirst})
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
	if entries[0].ID != "e3" {
		t.Errorf("expected newest first e3, got %q", entries[0].ID)
	}
}

func TestSessionState_OpenOperations(t *testing.T) {
	state := NewSessionState()
	// Start an operation.
	rec := &LaneRecord{
		RecordBase: RecordBase{ID: "r1", Seq: state.NextSequence(), Lane: "main", Timestamp: 1},
		Type:       "operation_started", Intent: Intent{Kind: "run"},
	}
	if err := state.ApplyMutation(&SessionMutation{Kind: "record", Record: rec}); err != nil {
		t.Fatalf("ApplyMutation failed: %v", err)
	}
	ops := state.FindOpenOperations("main", 0)
	if len(ops) != 1 {
		t.Fatalf("expected 1 open operation, got %d", len(ops))
	}
	// Finish it.
	fin := &LaneRecord{
		RecordBase: RecordBase{ID: "r2", Seq: state.NextSequence(), Lane: "main", Timestamp: 2},
		Type:       "operation_finished", RunID: "r1", Outcome: "completed",
	}
	if err := state.ApplyMutation(&SessionMutation{Kind: "record", Record: fin}); err != nil {
		t.Fatalf("ApplyMutation failed: %v", err)
	}
	ops = state.FindOpenOperations("main", 0)
	if len(ops) != 0 {
		t.Fatalf("expected 0 open operations, got %d", len(ops))
	}
}

func TestSessionState_UsageStats(t *testing.T) {
	state := NewSessionState()
	rec := &LaneRecord{
		RecordBase: RecordBase{ID: "r1", Seq: state.NextSequence(), Lane: "main", Timestamp: 1},
		Type:       "usage", Usage: Usage{Input: 10, Output: 5, CacheRead: 2, CacheWrite: 1, TotalTokens: 18, Cost: Cost{Total: 0.5}},
	}
	if err := state.ApplyMutation(&SessionMutation{Kind: "record", Record: rec}); err != nil {
		t.Fatalf("ApplyMutation failed: %v", err)
	}
	stats := state.GetStats()
	if stats.TotalTokens != 18 {
		t.Errorf("expected 18 total tokens, got %d", stats.TotalTokens)
	}
	if stats.CachedTokens != 2 {
		t.Errorf("expected 2 cached tokens, got %d", stats.CachedTokens)
	}
	if stats.CostTotal != 0.5 {
		t.Errorf("expected 0.5 cost, got %v", stats.CostTotal)
	}
}
