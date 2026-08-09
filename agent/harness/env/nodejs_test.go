package env

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/earendil-works/pi/go/agent/harness"
)

func TestNodeExecutionEnv_FileOps(t *testing.T) {
	dir := t.TempDir()
	e := NewNodeExecutionEnv(dir, "", nil)

	// Write a file.
	path := "sub/hello.txt"
	res := e.WriteFile(path, []byte("hello world"), context.Background())
	if res.IsErr() {
		t.Fatalf("WriteFile failed: %v", res.Error())
	}

	// Read it back.
	read := e.ReadTextFile(path, context.Background())
	if read.IsErr() {
		t.Fatalf("ReadTextFile failed: %v", read.Error())
	}
	if read.Value() != "hello world" {
		t.Errorf("expected 'hello world', got %q", read.Value())
	}

	// FileInfo.
	info := e.FileInfo(path, context.Background())
	if info.IsErr() {
		t.Fatalf("FileInfo failed: %v", info.Error())
	}
	if info.Value().Kind != harness.FileKindFile {
		t.Errorf("expected file kind, got %v", info.Value().Kind)
	}

	// Exists.
	exists := e.Exists(path, context.Background())
	if exists.IsErr() || !exists.Value() {
		t.Errorf("expected exists=true")
	}
	missing := e.Exists("nope.txt", context.Background())
	if missing.IsErr() || missing.Value() {
		t.Errorf("expected exists=false for missing file")
	}

	// ListDir.
	list := e.ListDir("sub", context.Background())
	if list.IsErr() {
		t.Fatalf("ListDir failed: %v", list.Error())
	}
	if len(list.Value()) != 1 {
		t.Errorf("expected 1 entry, got %d", len(list.Value()))
	}

	// ReadTextLines with maxLines.
	lines := e.ReadTextLines(path, &harness.ReadLinesOptions{MaxLines: 1})
	if lines.IsErr() {
		t.Fatalf("ReadTextLines failed: %v", lines.Error())
	}
	if len(lines.Value()) != 1 {
		t.Errorf("expected 1 line, got %d", len(lines.Value()))
	}

	// Remove.
	rm := e.Remove("sub", &harness.RemoveOptions{Recursive: true})
	if rm.IsErr() {
		t.Fatalf("Remove failed: %v", rm.Error())
	}
}

func TestNodeExecutionEnv_Exec(t *testing.T) {
	dir := t.TempDir()
	e := NewNodeExecutionEnv(dir, "", nil)

	res := e.Exec("echo hello", nil)
	if res.IsErr() {
		t.Fatalf("Exec failed: %v", res.Error())
	}
	if res.Value().ExitCode != 0 {
		t.Errorf("expected exit code 0, got %d", res.Value().ExitCode)
	}
	if res.Value().Stdout != "hello\n" {
		t.Errorf("expected 'hello\\n', got %q", res.Value().Stdout)
	}
}

func TestNodeExecutionEnv_ExecNonZero(t *testing.T) {
	dir := t.TempDir()
	e := NewNodeExecutionEnv(dir, "", nil)

	res := e.Exec("exit 3", nil)
	if res.IsErr() {
		t.Fatalf("Exec failed: %v", res.Error())
	}
	if res.Value().ExitCode != 3 {
		t.Errorf("expected exit code 3, got %d", res.Value().ExitCode)
	}
}

func TestNodeExecutionEnv_ExecTimeout(t *testing.T) {
	dir := t.TempDir()
	e := NewNodeExecutionEnv(dir, "", nil)
	timeout := 1.0
	res := e.Exec("sleep 5", &harness.ShellExecOptions{Timeout: &timeout})
	if res.IsErr() {
		if res.Error().Code != harness.ExecutionErrorTimeout {
			t.Fatalf("expected timeout error, got %v", res.Error())
		}
	} else {
		t.Errorf("expected timeout error, got success")
	}
}

func TestNodeExecutionEnv_ExecCwd(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	os.MkdirAll(sub, 0o755)
	e := NewNodeExecutionEnv(dir, "", nil)

	res := e.Exec("pwd", &harness.ShellExecOptions{Cwd: "sub"})
	if res.IsErr() {
		t.Fatalf("Exec failed: %v", res.Error())
	}
	if res.Value().Stdout != sub+"\n" {
		t.Errorf("expected cwd %q, got %q", sub, res.Value().Stdout)
	}
}
