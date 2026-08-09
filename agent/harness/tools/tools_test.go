package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness/env"
)

func newTestEnv(t *testing.T) (context.Context, string) {
	t.Helper()
	dir := t.TempDir()
	e := env.NewNodeExecutionEnv(dir, "", nil)
	ctx := WithEnv(context.Background(), e)
	return ctx, dir
}

func TestWriteTool(t *testing.T) {
	ctx, dir := newTestEnv(t)
	tool := CreateWriteTool()

	res, err := tool.Execute(ctx, "call_1", map[string]any{"path": "a/b.txt", "content": "hello"}, nil)
	if err != nil {
		t.Fatalf("WriteTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected content")
	}
	data, err := os.ReadFile(filepath.Join(dir, "a", "b.txt"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("expected 'hello', got %q", string(data))
	}
}

func TestReadTool(t *testing.T) {
	ctx, dir := newTestEnv(t)
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte("line1\nline2\nline3"), 0o644)

	tool := CreateReadTool(nil)
	res, err := tool.Execute(ctx, "call_1", map[string]any{"path": "f.txt"}, nil)
	if err != nil {
		t.Fatalf("ReadTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected content")
	}
	text := res.Content[0].Text
	if text != "line1\nline2\nline3" {
		t.Errorf("expected full content, got %q", text)
	}
}

func TestEditTool(t *testing.T) {
	ctx, dir := newTestEnv(t)
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello world\nfoo bar\n"), 0o644)

	tool := CreateEditTool()
	res, err := tool.Execute(ctx, "call_1", map[string]any{
		"path": "f.txt",
		"edits": []any{
			map[string]any{"oldText": "hello world", "newText": "hello Go"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("EditTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected content")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "f.txt"))
	if string(data) != "hello Go\nfoo bar\n" {
		t.Errorf("expected edited content, got %q", string(data))
	}
}

func TestEditTool_NotFound(t *testing.T) {
	ctx, dir := newTestEnv(t)
	os.WriteFile(filepath.Join(dir, "f.txt"), []byte("hello\n"), 0o644)

	tool := CreateEditTool()
	_, err := tool.Execute(ctx, "call_1", map[string]any{
		"path": "f.txt",
		"edits": []any{
			map[string]any{"oldText": "nonexistent", "newText": "x"},
		},
	}, nil)
	if err == nil {
		t.Fatalf("expected error for not found text")
	}
}

func TestBashTool(t *testing.T) {
	ctx, _ := newTestEnv(t)
	tool := CreateBashTool(nil)
	res, err := tool.Execute(ctx, "call_1", map[string]any{"command": "echo hello"}, nil)
	if err != nil {
		t.Fatalf("BashTool failed: %v", err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("expected content")
	}
	if res.Content[0].Text != "hello\n" {
		t.Errorf("expected 'hello\\n', got %q", res.Content[0].Text)
	}
}

func TestBashTool_NonZeroExit(t *testing.T) {
	ctx, _ := newTestEnv(t)
	tool := CreateBashTool(nil)
	_, err := tool.Execute(ctx, "call_1", map[string]any{"command": "exit 3"}, nil)
	if err == nil {
		t.Fatalf("expected error for non-zero exit")
	}
}

func TestImageDetection(t *testing.T) {
	// JPEG signature.
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}
	if mime := DetectSupportedImageMimeType(jpeg); mime != "image/jpeg" {
		t.Errorf("expected image/jpeg, got %q", mime)
	}

	// PNG signature.
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	if mime := DetectSupportedImageMimeType(png); mime != "image/png" {
		t.Errorf("expected image/png, got %q", mime)
	}

	// Unknown.
	if mime := DetectSupportedImageMimeType([]byte("random")); mime != "" {
		t.Errorf("expected empty mime, got %q", mime)
	}
}

func TestApplyEditsToNormalizedContent(t *testing.T) {
	content := "line1\nline2\nline3\n"
	edits := []Edit{{OldText: "line2", NewText: "changed"}}
	res, err := ApplyEditsToNormalizedContent(content, edits, "f.txt")
	if err != nil {
		t.Fatalf("ApplyEdits failed: %v", err)
	}
	if res.NewContent != "line1\nchanged\nline3\n" {
		t.Errorf("expected edited content, got %q", res.NewContent)
	}
}

func TestApplyEdits_Overlap(t *testing.T) {
	content := "abcdef"
	edits := []Edit{
		{OldText: "abc", NewText: "x"},
		{OldText: "bcd", NewText: "y"},
	}
	_, err := ApplyEditsToNormalizedContent(content, edits, "f.txt")
	if err == nil {
		t.Fatalf("expected overlap error")
	}
}

var _ = agent.AgentTool{}
