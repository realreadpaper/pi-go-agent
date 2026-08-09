package jsonl

import (
	"encoding/json"
	"testing"

	"github.com/earendil-works/pi/go/agent/harness/env"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

func TestJsonlSessionRepo_CreateAndLoad(t *testing.T) {
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	repo := NewJsonlSessionRepo(JsonlSessionRepoOptions{Fs: &FileSystemAdapter{FS: e}, SessionsRoot: dir})

	sess, err := repo.Create(JsonlSessionCreateOptions{ID: "s1", Cwd: dir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Append a message.
	id, err := sess.AppendMessage(json.RawMessage(`{"role":"user","content":"hello"}`))
	if err != nil {
		t.Fatalf("AppendMessage failed: %v", err)
	}
	if id == "" {
		t.Fatalf("expected non-empty id")
	}

	// Set a name.
	if err := sess.SetName("test session"); err != nil {
		t.Fatalf("SetName failed: %v", err)
	}

	// List sessions.
	metadatas, err := repo.List(JsonlSessionListOptions{Cwd: dir})
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(metadatas) != 1 {
		t.Fatalf("expected 1 session, got %d", len(metadatas))
	}

	// Reopen and verify persistence.
	opened, err := repo.Open(metadatas[0])
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	entries, err := opened.FindEntries(session.EntryQuery{})
	if err != nil {
		t.Fatalf("FindEntries failed: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after reload, got %d", len(entries))
	}
	name, ok, _ := opened.GetName()
	if !ok || name != "test session" {
		t.Errorf("expected name 'test session', got %q (ok=%v)", name, ok)
	}
}

func TestJsonlSessionRepo_Delete(t *testing.T) {
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	repo := NewJsonlSessionRepo(JsonlSessionRepoOptions{Fs: &FileSystemAdapter{FS: e}, SessionsRoot: dir})

	sess, err := repo.Create(JsonlSessionCreateOptions{ID: "s1", Cwd: dir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	md, _ := sess.GetMetadata()
	_ = md

	metadatas, _ := repo.List(JsonlSessionListOptions{Cwd: dir})
	if len(metadatas) != 1 {
		t.Fatalf("expected 1 session before delete")
	}
	if err := repo.Delete(metadatas[0]); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	metadatas, _ = repo.List(JsonlSessionListOptions{Cwd: dir})
	if len(metadatas) != 0 {
		t.Fatalf("expected 0 sessions after delete, got %d", len(metadatas))
	}
}

func TestJsonlCodec_RoundTrip(t *testing.T) {
	header := &JsonlV4Header{Kind: "header", Version: 4, ID: "s1", CreatedAt: 1000, Cwd: "/tmp"}
	line := EncodeHeader(header)
	parsed, err := ParseHeader(line)
	if err != nil {
		t.Fatalf("ParseHeader failed: %v", err)
	}
	if parsed.ID != "s1" {
		t.Errorf("expected id s1, got %q", parsed.ID)
	}

	// Mutation round-trip.
	entry := &session.Entry{Type: "message", ID: "e1", Seq: 1, ParentID: "", Timestamp: 1000, Message: json.RawMessage(`{"role":"user"}`)}
	m := &session.SessionMutation{Kind: "entry", Lane: "main", Entry: entry}
	encoded := EncodeMutation(m)
	parsedM, err := ParseMutation(encoded)
	if err != nil {
		t.Fatalf("ParseMutation failed: %v", err)
	}
	if parsedM.Kind != "entry" || parsedM.Entry.ID != "e1" {
		t.Errorf("expected entry e1, got %+v", parsedM)
	}
}
