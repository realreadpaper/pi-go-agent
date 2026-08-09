package compaction

import (
	"encoding/json"
	"testing"

	"github.com/earendil-works/pi/go/agent/harness/session"
)

func TestEstimateTokens(t *testing.T) {
	msg := json.RawMessage(`{"role":"user","content":"hello world"}`)
	tokens := EstimateTokens(msg)
	if tokens != 3 { // 11 chars / 4 = 2.75 -> ceil 3
		t.Errorf("expected 3 tokens, got %d", tokens)
	}
}

func TestShouldCompact(t *testing.T) {
	settings := CompactionSettings{Enabled: true, ReserveTokens: 1000}
	if !ShouldCompact(100000, 100000, settings) {
		t.Errorf("expected should compact when over threshold")
	}
	if ShouldCompact(50000, 100000, settings) {
		t.Errorf("expected not compact when under threshold")
	}
	disabled := CompactionSettings{Enabled: false, ReserveTokens: 1000}
	if ShouldCompact(100000, 100000, disabled) {
		t.Errorf("expected not compact when disabled")
	}
}

func TestFindCutPoint(t *testing.T) {
	var entries []*session.Entry
	for i := 0; i < 10; i++ {
		msg, _ := json.Marshal(map[string]any{"role": "user", "content": "message " + itoa(i)})
		entries = append(entries, &session.Entry{
			Type: "message", ID: "e" + itoa(i), Seq: i + 1, Timestamp: int64(i), Message: msg,
		})
	}
	cut := FindCutPoint(entries, 0, len(entries), 5)
	if cut.FirstKeptEntryIndex < 0 || cut.FirstKeptEntryIndex >= len(entries) {
		t.Fatalf("invalid cut point %d", cut.FirstKeptEntryIndex)
	}
}

func TestPrepareCompaction(t *testing.T) {
	var entries []*session.Entry
	for i := 0; i < 5; i++ {
		msg, _ := json.Marshal(map[string]any{"role": "user", "content": "message " + itoa(i)})
		entries = append(entries, &session.Entry{
			Type: "message", ID: "e" + itoa(i), Seq: i + 1, Timestamp: int64(i), Message: msg,
		})
	}
	prep, err := PrepareCompaction(entries, DefaultCompactionSettings)
	if err != nil {
		t.Fatalf("PrepareCompaction failed: %v", err)
	}
	if prep == nil {
		t.Fatalf("expected non-nil preparation")
	}
	if len(prep.MessagesToSummarize) == 0 && len(prep.RetainedTail) == 0 {
		t.Fatalf("expected some messages")
	}
}

func TestPrepareCompaction_Empty(t *testing.T) {
	prep, err := PrepareCompaction(nil, DefaultCompactionSettings)
	if err != nil {
		t.Fatalf("PrepareCompaction failed: %v", err)
	}
	if prep != nil {
		t.Fatalf("expected nil for empty entries")
	}
}

func TestFileOperations(t *testing.T) {
	fileOps := CreateFileOps()
	msg := json.RawMessage(`{"role":"assistant","content":[{"type":"toolCall","name":"read","arguments":{"path":"/tmp/a.txt"}}]}`)
	ExtractFileOpsFromMessage(msg, &fileOps)
	if !fileOps.Read["/tmp/a.txt"] {
		t.Errorf("expected read file tracked")
	}
	readFiles, modifiedFiles := ComputeFileLists(fileOps)
	if len(readFiles) != 1 || readFiles[0] != "/tmp/a.txt" {
		t.Errorf("expected read file /tmp/a.txt, got %v", readFiles)
	}
	if len(modifiedFiles) != 0 {
		t.Errorf("expected no modified files, got %v", modifiedFiles)
	}
}

func TestGenerateBranchSummary(t *testing.T) {
	var entries []*session.Entry
	for i := 0; i < 3; i++ {
		msg, _ := json.Marshal(map[string]any{"role": "user", "content": "branch message " + itoa(i)})
		entries = append(entries, &session.Entry{
			Type: "message", ID: "b" + itoa(i), Seq: i + 1, Timestamp: int64(i), Message: msg,
		})
	}
	result, err := GenerateBranchSummary(entries, GenerateBranchSummaryOptions{})
	if err != nil {
		t.Fatalf("GenerateBranchSummary failed: %v", err)
	}
	if result.Summary == "" {
		t.Fatalf("expected non-empty summary")
	}
}

func TestCollectEntriesForBranchSummary(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, _ := repo.Create(session.SessionCreateOptions{ID: "s1"})
	msg, _ := json.Marshal(map[string]any{"role": "user", "content": "hi"})
	id, _ := sess.AppendMessage(msg)

	result, err := CollectEntriesForBranchSummary(sess, id, id)
	if err != nil {
		t.Fatalf("CollectEntries failed: %v", err)
	}
	if result.CommonAncestorID != id {
		t.Errorf("expected common ancestor %q, got %q", id, result.CommonAncestorID)
	}
}
