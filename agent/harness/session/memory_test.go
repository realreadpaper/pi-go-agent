package session

import (
	"encoding/json"
	"testing"
)

func TestInMemorySessionRepo(t *testing.T) {
	repo := NewInMemorySessionRepo()
	sess, err := repo.Create(SessionCreateOptions{ID: "s1"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Append a message.
	id, err := sess.AppendMessage(json.RawMessage(`{"role":"user","content":"hi"}`))
	if err != nil {
		t.Fatalf("AppendMessage failed: %v", err)
	}
	if id == "" {
		t.Fatalf("expected non-empty id")
	}

	// Get it back.
	entry, err := sess.GetEntry(id)
	if err != nil {
		t.Fatalf("GetEntry failed: %v", err)
	}
	if entry == nil || entry.Type != "message" {
		t.Fatalf("expected message entry")
	}

	// Find entries.
	entries, err := sess.FindEntries(EntryQuery{})
	if err != nil {
		t.Fatalf("FindEntries failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}

	// Stats.
	stats, _ := sess.GetStats()
	if stats.MessageCount != 1 {
		t.Errorf("expected 1 message, got %d", stats.MessageCount)
	}
}

func TestInMemorySessionRepo_Open(t *testing.T) {
	repo := NewInMemorySessionRepo()
	sess, _ := repo.Create(SessionCreateOptions{ID: "s1"})
	_, _ = sess.AppendMessage(json.RawMessage(`{"role":"user","content":"hi"}`))

	// Open the same session.
	opened, err := repo.Open(SessionMetadata{ID: "s1"})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	entries, _ := opened.FindEntries(EntryQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after reopen, got %d", len(entries))
	}
}

func TestInMemorySessionRepo_Fork(t *testing.T) {
	repo := NewInMemorySessionRepo()
	sess, _ := repo.Create(SessionCreateOptions{ID: "s1"})
	_, _ = sess.AppendMessage(json.RawMessage(`{"role":"user","content":"hi"}`))

	forked, err := repo.Fork(SessionMetadata{ID: "s1"}, ForkOptions{Scope: "tree"})
	if err != nil {
		t.Fatalf("Fork failed: %v", err)
	}
	entries, _ := forked.FindEntries(EntryQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry in fork, got %d", len(entries))
	}
}

func TestInMemorySessionRepo_Delete(t *testing.T) {
	repo := NewInMemorySessionRepo()
	_, _ = repo.Create(SessionCreateOptions{ID: "s1"})
	if err := repo.Delete(SessionMetadata{ID: "s1"}); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if _, err := repo.Open(SessionMetadata{ID: "s1"}); err == nil {
		t.Fatalf("expected error opening deleted session")
	}
}
