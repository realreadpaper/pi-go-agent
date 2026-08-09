package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// mockEnv is a minimal in-memory ExecutionEnv for tests.
type mockEnv struct {
	root string
}

func newTestEnv(root string) *mockEnv {
	return &mockEnv{root: root}
}

func (m *mockEnv) Cwd() string { return m.root }

func (m *mockEnv) resolve(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(m.root, path))
}

func (m *mockEnv) AbsolutePath(path string, ctx context.Context) Result[string, *FileError] {
	return Ok[string, *FileError](m.resolve(path))
}

func (m *mockEnv) JoinPath(parts []string, ctx context.Context) Result[string, *FileError] {
	return Ok[string, *FileError](filepath.Join(parts...))
}

func (m *mockEnv) ReadTextFile(path string, ctx context.Context) Result[string, *FileError] {
	data, err := os.ReadFile(m.resolve(path))
	if err != nil {
		return Err[string, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	return Ok[string, *FileError](string(data))
}

func (m *mockEnv) ReadTextLines(path string, opts *ReadLinesOptions) Result[[]string, *FileError] {
	data, err := os.ReadFile(m.resolve(path))
	if err != nil {
		return Err[[]string, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if opts != nil && opts.MaxLines > 0 && len(lines) > opts.MaxLines {
		lines = lines[:opts.MaxLines]
	}
	return Ok[[]string, *FileError](lines)
}

func (m *mockEnv) ReadBinaryFile(path string, ctx context.Context) Result[[]byte, *FileError] {
	data, err := os.ReadFile(m.resolve(path))
	if err != nil {
		return Err[[]byte, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	return Ok[[]byte, *FileError](data)
}

func (m *mockEnv) WriteFile(path string, content []byte, ctx context.Context) Result[struct{}, *FileError] {
	resolved := m.resolve(path)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	if err := os.WriteFile(resolved, content, 0o644); err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	return Ok[struct{}, *FileError](struct{}{})
}

func (m *mockEnv) AppendFile(path string, content []byte, ctx context.Context) Result[struct{}, *FileError] {
	resolved := m.resolve(path)
	f, err := os.OpenFile(resolved, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	defer f.Close()
	_, _ = f.Write(content)
	return Ok[struct{}, *FileError](struct{}{})
}

func (m *mockEnv) RenameFile(source, dest string, ctx context.Context) Result[struct{}, *FileError] {
	if err := os.Rename(m.resolve(source), m.resolve(dest)); err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: source})
	}
	return Ok[struct{}, *FileError](struct{}{})
}

func (m *mockEnv) FileInfo(path string, ctx context.Context) Result[FileInfo, *FileError] {
	resolved := m.resolve(path)
	info, err := os.Lstat(resolved)
	if err != nil {
		return Err[FileInfo, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	kind := FileKindFile
	if info.IsDir() {
		kind = FileKindDirectory
	} else if info.Mode()&os.ModeSymlink != 0 {
		kind = FileKindSymlink
	}
	return Ok[FileInfo, *FileError](FileInfo{Name: filepath.Base(resolved), Path: resolved, Kind: kind, Size: info.Size(), MtimeMs: info.ModTime().UnixMilli()})
}

func (m *mockEnv) ListDir(path string, ctx context.Context) Result[[]FileInfo, *FileError] {
	resolved := m.resolve(path)
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return Err[[]FileInfo, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	var out []FileInfo
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		kind := FileKindFile
		if info.IsDir() {
			kind = FileKindDirectory
		}
		out = append(out, FileInfo{Name: e.Name(), Path: filepath.Join(resolved, e.Name()), Kind: kind, Size: info.Size(), MtimeMs: info.ModTime().UnixMilli()})
	}
	return Ok[[]FileInfo, *FileError](out)
}

func (m *mockEnv) CanonicalPath(path string, ctx context.Context) Result[string, *FileError] {
	real, err := filepath.EvalSymlinks(m.resolve(path))
	if err != nil {
		return Err[string, *FileError](&FileError{Code: FileErrorNotFound, Message: err.Error(), Path: path})
	}
	return Ok[string, *FileError](real)
}

func (m *mockEnv) Exists(path string, ctx context.Context) Result[bool, *FileError] {
	_, err := os.Lstat(m.resolve(path))
	if err != nil {
		if os.IsNotExist(err) {
			return Ok[bool, *FileError](false)
		}
		return Err[bool, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	return Ok[bool, *FileError](true)
}

func (m *mockEnv) CreateDir(path string, opts *CreateDirOptions) Result[struct{}, *FileError] {
	if err := os.MkdirAll(m.resolve(path), 0o755); err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	return Ok[struct{}, *FileError](struct{}{})
}

func (m *mockEnv) Remove(path string, opts *RemoveOptions) Result[struct{}, *FileError] {
	if err := os.RemoveAll(m.resolve(path)); err != nil {
		return Err[struct{}, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error(), Path: path})
	}
	return Ok[struct{}, *FileError](struct{}{})
}

func (m *mockEnv) CreateTempDir(prefix string, ctx context.Context) Result[string, *FileError] {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return Err[string, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error()})
	}
	return Ok[string, *FileError](dir)
}

func (m *mockEnv) CreateTempFile(opts *CreateTempFileOptions) Result[string, *FileError] {
	f, err := os.CreateTemp("", "tmp-")
	if err != nil {
		return Err[string, *FileError](&FileError{Code: FileErrorUnknown, Message: err.Error()})
	}
	name := f.Name()
	f.Close()
	return Ok[string, *FileError](name)
}

func (m *mockEnv) Cleanup() error { return nil }

func (m *mockEnv) Exec(command string, opts *ShellExecOptions) Result[ExecResult, *ExecutionError] {
	return Err[ExecResult, *ExecutionError](&ExecutionError{Code: ExecutionErrorUnknown, Message: "not implemented"})
}
