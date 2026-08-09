package harness_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/compaction"
	"github.com/earendil-works/pi/go/agent/harness/env"
	"github.com/earendil-works/pi/go/agent/harness/session"
	"github.com/earendil-works/pi/go/agent/harness/session/jsonl"
	"github.com/earendil-works/pi/go/agent/harness/tools"
)

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// TestE2E_FileTools_RealEnv verifies the file tools against a real filesystem.
func TestE2E_FileTools_RealEnv(t *testing.T) {
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	ctx := tools.WithEnv(context.Background(), e)

	// Write a file.
	writeTool := tools.CreateWriteTool()
	res, err := writeTool.Execute(ctx, "call_1", map[string]any{"path": "a/b.txt", "content": "hello world"}, nil)
	if err != nil {
		t.Fatalf("WriteTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected write result content")
	}

	// Read it back.
	readTool := tools.CreateReadTool(nil)
	res, err = readTool.Execute(ctx, "call_2", map[string]any{"path": "a/b.txt"}, nil)
	if err != nil {
		t.Fatalf("ReadTool failed: %v", err)
	}
	if len(res.Content) == 0 || res.Content[0].Text != "hello world" {
		t.Fatalf("expected read content 'hello world', got %+v", res.Content)
	}

	// Edit it.
	editTool := tools.CreateEditTool()
	res, err = editTool.Execute(ctx, "call_3", map[string]any{
		"path":  "a/b.txt",
		"edits": []any{map[string]any{"oldText": "hello", "newText": "goodbye"}},
	}, nil)
	if err != nil {
		t.Fatalf("EditTool failed: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a", "b.txt"))
	if string(data) != "goodbye world" {
		t.Fatalf("expected edited content, got %q", string(data))
	}
}

// TestE2E_BashTool_RealEnv verifies the bash tool against a real shell.
func TestE2E_BashTool_RealEnv(t *testing.T) {
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	ctx := tools.WithEnv(context.Background(), e)

	bashTool := tools.CreateBashTool(nil)
	res, err := bashTool.Execute(ctx, "call_1", map[string]any{"command": "echo hello && pwd"}, nil)
	if err != nil {
		t.Fatalf("BashTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected bash output")
	}
	output := res.Content[0].Text
	if !strings.Contains(output, "hello") {
		t.Errorf("expected hello in output, got %q", output)
	}
	if !strings.Contains(output, dir) {
		t.Errorf("expected cwd in output, got %q", output)
	}
}

// TestE2E_JsonlSessionPersistence verifies a session survives reload.
func TestE2E_JsonlSessionPersistence(t *testing.T) {
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	repo := jsonl.NewJsonlSessionRepo(jsonl.JsonlSessionRepoOptions{Fs: &jsonl.FileSystemAdapter{FS: e}, SessionsRoot: dir})

	sess, err := repo.Create(jsonl.JsonlSessionCreateOptions{ID: "e2e", Cwd: dir})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	msg, _ := json.Marshal(map[string]any{"role": "user", "content": "hello", "timestamp": 1})
	if _, err := sess.AppendMessage(msg); err != nil {
		t.Fatalf("AppendMessage failed: %v", err)
	}
	if err := sess.SetName("e2e session"); err != nil {
		t.Fatalf("SetName failed: %v", err)
	}

	// Reload from disk.
	metadatas, err := repo.List(jsonl.JsonlSessionListOptions{Cwd: dir})
	if err != nil || len(metadatas) != 1 {
		t.Fatalf("expected 1 session, got %d (err=%v)", len(metadatas), err)
	}
	reloaded, err := repo.Open(metadatas[0])
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	entries, _ := reloaded.FindEntries(session.EntryQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry after reload, got %d", len(entries))
	}
	name, ok, _ := reloaded.GetName()
	if !ok || name != "e2e session" {
		t.Errorf("expected name 'e2e session', got %q (ok=%v)", name, ok)
	}
}

// TestE2E_Compaction verifies compaction preparation on a real session.
func TestE2E_Compaction(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, _ := repo.Create(session.SessionCreateOptions{ID: "s1"})
	for i := 0; i < 20; i++ {
		msg, _ := json.Marshal(map[string]any{"role": "user", "content": "message " + itoa(i), "timestamp": int64(i)})
		_, _ = sess.AppendMessage(msg)
	}
	entries, _ := sess.FindEntries(session.EntryQuery{Order: session.EntryOrderOldestFirst})

	prep, err := compaction.PrepareCompaction(entries, compaction.DefaultCompactionSettings)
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

// TestE2E_Skills_RealEnv verifies skill loading from a real directory.
func TestE2E_Skills_RealEnv(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "go")
	os.MkdirAll(skillDir, 0o755)
	os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\ndescription: Go development\n---\nUse gofmt\n"), 0o644)

	e := env.NewNodeExecutionEnv(dir, "", nil)
	skills, diagnostics := harness.LoadSkills(e, []string{dir})
	if len(skills) != 1 {
		t.Fatalf("expected 1 skill, got %d (diagnostics: %v)", len(skills), diagnostics)
	}
	if skills[0].Name != "go" {
		t.Errorf("expected skill go, got %q", skills[0].Name)
	}
	prompt := harness.FormatSkillsForSystemPrompt(skills)
	if !strings.Contains(prompt, "<available_skills>") {
		t.Errorf("expected skills in system prompt")
	}
}

// TestE2E_AgentHarness_RealSession verifies the harness with a real session.
func TestE2E_AgentHarness_RealSession(t *testing.T) {
	repo := session.NewInMemorySessionRepo()
	sess, _ := repo.Create(session.SessionCreateOptions{ID: "s1"})
	h := harness.NewAgentHarness(harness.AgentHarnessOptions{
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
	entries, _ := sess.FindEntries(session.EntryQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
}

// TestE2E_Telemetry verifies telemetry records spans.
func TestE2E_Telemetry(t *testing.T) {
	ctx := harness.NewInMemoryTelemetryContext()
	span := harness.StartAiSpan(ctx, "stream", "opencode-go", "deepseek-v4-flash", "openai-completions", true)
	ctx.RecordEvent(span, "chunk", map[string]any{"count": 1})
	ctx.EndSpan(span, map[string]any{"pi.ai.usage.total_tokens": 100}, "ok")
	spans := ctx.Spans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Name != "pi.ai.request" {
		t.Errorf("expected span name, got %q", spans[0].Name)
	}
}
