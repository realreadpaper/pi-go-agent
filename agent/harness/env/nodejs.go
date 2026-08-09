package env

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/earendil-works/pi/go/agent/harness"
)

const (
	maxTimeoutMs      = 2147483647
	maxTimeoutSeconds = maxTimeoutMs / 1000
	exitStdioGraceMs  = 100
)

// NodeExecutionEnv implements ExecutionEnv using the Go standard library.
type NodeExecutionEnv struct {
	cwd       string
	shellPath string
	shellEnv  map[string]string

	mu              sync.Mutex
	activeChildPids map[int]bool
}

// NewNodeExecutionEnv creates a NodeExecutionEnv.
func NewNodeExecutionEnv(cwd string, shellPath string, shellEnv map[string]string) *NodeExecutionEnv {
	return &NodeExecutionEnv{
		cwd:             cwd,
		shellPath:       shellPath,
		shellEnv:        shellEnv,
		activeChildPids: map[int]bool{},
	}
}

// Cwd returns the current working directory.
func (e *NodeExecutionEnv) Cwd() string { return e.cwd }

func resolvePath(cwd, path string) string {
	normalized := path
	if normalized == "~" {
		home, _ := os.UserHomeDir()
		normalized = home
	} else if strings.HasPrefix(normalized, "~/") {
		home, _ := os.UserHomeDir()
		normalized = filepath.Join(home, normalized[2:])
	} else if strings.HasPrefix(normalized, "file://") {
		normalized = strings.TrimPrefix(normalized, "file://")
	}
	if filepath.IsAbs(normalized) {
		return filepath.Clean(normalized)
	}
	return filepath.Clean(filepath.Join(cwd, normalized))
}

func fileKindFromInfo(info os.FileInfo) (harness.FileKind, bool) {
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return harness.FileKindSymlink, true
	case info.IsDir():
		return harness.FileKindDirectory, true
	case info.Mode().IsRegular():
		return harness.FileKindFile, true
	}
	return "", false
}

func fileInfoFromInfo(path string, info os.FileInfo) harness.Result[harness.FileInfo, *harness.FileError] {
	kind, ok := fileKindFromInfo(info)
	if !ok {
		return harness.Err[harness.FileInfo, *harness.FileError](&harness.FileError{Code: harness.FileErrorInvalid, Message: "Unsupported file type", Path: path})
	}
	return harness.Ok[harness.FileInfo, *harness.FileError](harness.FileInfo{
		Name:    filepath.Base(path),
		Path:    path,
		Kind:    kind,
		Size:    info.Size(),
		MtimeMs: info.ModTime().UnixMilli(),
	})
}

func toFileError(err error, fallbackPath string) *harness.FileError {
	if fe, ok := err.(*harness.FileError); ok {
		return fe
	}
	path := fallbackPath
	code := harness.FileErrorUnknown
	switch {
	case os.IsNotExist(err):
		code = harness.FileErrorNotFound
	case os.IsPermission(err):
		code = harness.FileErrorPermissionDenied
	case err == context.Canceled || err == context.DeadlineExceeded:
		code = harness.FileErrorAborted
	}
	return &harness.FileError{Code: code, Message: err.Error(), Path: path, Cause: err}
}

func abortResult[T any](ctx context.Context, path string) *harness.FileError {
	if ctx != nil && ctx.Err() != nil {
		return &harness.FileError{Code: harness.FileErrorAborted, Message: "aborted", Path: path}
	}
	return nil
}

// AbsolutePath returns an absolute addressed path.
func (e *NodeExecutionEnv) AbsolutePath(path string, ctx context.Context) harness.Result[string, *harness.FileError] {
	return harness.Ok[string, *harness.FileError](resolvePath(e.cwd, path))
}

// JoinPath joins path segments.
func (e *NodeExecutionEnv) JoinPath(parts []string, ctx context.Context) harness.Result[string, *harness.FileError] {
	return harness.Ok[string, *harness.FileError](filepath.Join(parts...))
}

// ReadTextFile reads a UTF-8 text file.
func (e *NodeExecutionEnv) ReadTextFile(path string, ctx context.Context) harness.Result[string, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	if aborted := abortResult[string](ctx, resolved); aborted != nil {
		return harness.Err[string, *harness.FileError](aborted)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return harness.Err[string, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[string, *harness.FileError](string(data))
}

// ReadTextLines reads UTF-8 text lines.
func (e *NodeExecutionEnv) ReadTextLines(path string, opts *harness.ReadLinesOptions) harness.Result[[]string, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	var ctx context.Context
	maxLines := 0
	if opts != nil {
		ctx = opts.AbortSignal
		maxLines = opts.MaxLines
	}
	if aborted := abortResult[[]string](ctx, resolved); aborted != nil {
		return harness.Err[[]string, *harness.FileError](aborted)
	}
	if maxLines <= 0 {
		return harness.Ok[[]string, *harness.FileError]([]string{})
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return harness.Err[[]string, *harness.FileError](toFileError(err, resolved))
	}
	content := string(data)
	lines := strings.Split(content, "\n")
	if strings.HasSuffix(content, "\n") {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return harness.Ok[[]string, *harness.FileError](lines)
}

// ReadBinaryFile reads a binary file.
func (e *NodeExecutionEnv) ReadBinaryFile(path string, ctx context.Context) harness.Result[[]byte, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	if aborted := abortResult[[]byte](ctx, resolved); aborted != nil {
		return harness.Err[[]byte, *harness.FileError](aborted)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return harness.Err[[]byte, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[[]byte, *harness.FileError](data)
}

// WriteFile creates or overwrites a file.
func (e *NodeExecutionEnv) WriteFile(path string, content []byte, ctx context.Context) harness.Result[struct{}, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	if aborted := abortResult[struct{}](ctx, resolved); aborted != nil {
		return harness.Err[struct{}, *harness.FileError](aborted)
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	if err := os.WriteFile(resolved, content, 0o644); err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[struct{}, *harness.FileError](struct{}{})
}

// AppendFile creates or appends to a file.
func (e *NodeExecutionEnv) AppendFile(path string, content []byte, ctx context.Context) harness.Result[struct{}, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	f, err := os.OpenFile(resolved, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	defer f.Close()
	if _, err := f.Write(content); err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[struct{}, *harness.FileError](struct{}{})
}

// RenameFile atomically renames a file.
func (e *NodeExecutionEnv) RenameFile(sourcePath, destinationPath string, ctx context.Context) harness.Result[struct{}, *harness.FileError] {
	source := resolvePath(e.cwd, sourcePath)
	destination := resolvePath(e.cwd, destinationPath)
	if aborted := abortResult[struct{}](ctx, destination); aborted != nil {
		return harness.Err[struct{}, *harness.FileError](aborted)
	}
	if err := os.Rename(source, destination); err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, source))
	}
	return harness.Ok[struct{}, *harness.FileError](struct{}{})
}

// FileInfo returns metadata for the addressed path.
func (e *NodeExecutionEnv) FileInfo(path string, ctx context.Context) harness.Result[harness.FileInfo, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	info, err := os.Lstat(resolved)
	if err != nil {
		return harness.Err[harness.FileInfo, *harness.FileError](toFileError(err, resolved))
	}
	return fileInfoFromInfo(resolved, info)
}

// ListDir lists direct children of a directory.
func (e *NodeExecutionEnv) ListDir(path string, ctx context.Context) harness.Result[[]harness.FileInfo, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	if aborted := abortResult[[]harness.FileInfo](ctx, resolved); aborted != nil {
		return harness.Err[[]harness.FileInfo, *harness.FileError](aborted)
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return harness.Err[[]harness.FileInfo, *harness.FileError](toFileError(err, resolved))
	}
	var infos []harness.FileInfo
	for _, entry := range entries {
		entryPath := filepath.Join(resolved, entry.Name())
		info, err := os.Lstat(entryPath)
		if err != nil {
			return harness.Err[[]harness.FileInfo, *harness.FileError](toFileError(err, entryPath))
		}
		fi := fileInfoFromInfo(entryPath, info)
		if fi.IsOk() {
			infos = append(infos, fi.Value())
		}
	}
	return harness.Ok[[]harness.FileInfo, *harness.FileError](infos)
}

// CanonicalPath returns the canonical path, resolving symlinks.
func (e *NodeExecutionEnv) CanonicalPath(path string, ctx context.Context) harness.Result[string, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	real, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return harness.Err[string, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[string, *harness.FileError](real)
}

// Exists returns false for missing paths.
func (e *NodeExecutionEnv) Exists(path string, ctx context.Context) harness.Result[bool, *harness.FileError] {
	result := e.FileInfo(path, ctx)
	if result.IsOk() {
		return harness.Ok[bool, *harness.FileError](true)
	}
	if result.Error().Code == harness.FileErrorNotFound {
		return harness.Ok[bool, *harness.FileError](false)
	}
	return harness.Err[bool, *harness.FileError](result.Error())
}

// CreateDir creates a directory.
func (e *NodeExecutionEnv) CreateDir(path string, opts *harness.CreateDirOptions) harness.Result[struct{}, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	recursive := true
	if opts != nil {
		recursive = opts.Recursive
	}
	var err error
	if recursive {
		err = os.MkdirAll(resolved, 0o755)
	} else {
		err = os.Mkdir(resolved, 0o755)
	}
	if err != nil {
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[struct{}, *harness.FileError](struct{}{})
}

// Remove removes a file or directory.
func (e *NodeExecutionEnv) Remove(path string, opts *harness.RemoveOptions) harness.Result[struct{}, *harness.FileError] {
	resolved := resolvePath(e.cwd, path)
	recursive := false
	force := false
	if opts != nil {
		recursive = opts.Recursive
		force = opts.Force
	}
	var err error
	if recursive {
		err = os.RemoveAll(resolved)
	} else {
		err = os.Remove(resolved)
	}
	if err != nil {
		if force && os.IsNotExist(err) {
			return harness.Ok[struct{}, *harness.FileError](struct{}{})
		}
		return harness.Err[struct{}, *harness.FileError](toFileError(err, resolved))
	}
	return harness.Ok[struct{}, *harness.FileError](struct{}{})
}

// CreateTempDir creates a temporary directory.
func (e *NodeExecutionEnv) CreateTempDir(prefix string, ctx context.Context) harness.Result[string, *harness.FileError] {
	if prefix == "" {
		prefix = "tmp-"
	}
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return harness.Err[string, *harness.FileError](toFileError(err, ""))
	}
	return harness.Ok[string, *harness.FileError](dir)
}

// CreateTempFile creates a temporary file.
func (e *NodeExecutionEnv) CreateTempFile(opts *harness.CreateTempFileOptions) harness.Result[string, *harness.FileError] {
	prefix := ""
	suffix := ""
	if opts != nil {
		prefix = opts.Prefix
		suffix = opts.Suffix
	}
	dir := e.CreateTempDir("tmp-", nil)
	if dir.IsErr() {
		return harness.Err[string, *harness.FileError](dir.Error())
	}
	filePath := filepath.Join(dir.Value(), prefix+randomID()+suffix)
	if err := os.WriteFile(filePath, []byte{}, 0o644); err != nil {
		return harness.Err[string, *harness.FileError](toFileError(err, filePath))
	}
	return harness.Ok[string, *harness.FileError](filePath)
}

// Cleanup kills all active child processes.
func (e *NodeExecutionEnv) Cleanup() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for pid := range e.activeChildPids {
		killProcessTree(pid)
	}
	e.activeChildPids = map[int]bool{}
	return nil
}

func randomID() string {
	return time.Now().Format("20060102150405.000000000")
}

func killProcessTree(pid int) {
	// Kill the process group (negative pid) if possible, else the process.
	proc, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = proc.Kill()
}

// Exec executes a shell command.
func (e *NodeExecutionEnv) Exec(command string, opts *harness.ShellExecOptions) harness.Result[harness.ExecResult, *harness.ExecutionError] {
	if opts != nil && opts.AbortSignal != nil && opts.AbortSignal.Err() != nil {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{Code: harness.ExecutionErrorAborted, Message: "aborted"})
	}
	timeoutMs, terr := resolveTimeoutMs(opts)
	if terr != nil {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](terr)
	}

	cwd := e.cwd
	if opts != nil && opts.Cwd != "" {
		cwd = resolvePath(e.cwd, opts.Cwd)
	}
	shellConfig := e.getShellConfig()
	if shellConfig == nil {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{Code: harness.ExecutionErrorShellUnavailable, Message: "No bash shell found"})
	}
	if _, err := os.Stat(cwd); err != nil {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{
			Code: harness.ExecutionErrorSpawnError, Message: "Working directory does not exist: " + cwd + "\nCannot execute bash commands.",
		})
	}

	ctx := context.Background()
	var cancel context.CancelFunc
	if timeoutMs != nil {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*timeoutMs)*time.Millisecond)
		defer cancel()
	}
	if opts != nil && opts.AbortSignal != nil {
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-opts.AbortSignal.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	args := append([]string{}, shellConfig.args...)
	if shellConfig.commandTransport == "stdin" {
		args = shellConfig.args
	} else {
		args = append(args, command)
	}

	cmd := exec.CommandContext(ctx, shellConfig.shell, args...)
	cmd.Dir = cwd
	cmd.Env = e.getShellEnv(opts)

	var stdout, stderr strings.Builder
	if opts != nil && (opts.OnStdout != nil || opts.OnStderr != nil) {
		cmd.Stdout = &callbackWriter{fn: func(p []byte) {
			if opts.OnStdout != nil {
				opts.OnStdout(string(p))
			}
			stdout.Write(p)
		}}
		cmd.Stderr = &callbackWriter{fn: func(p []byte) {
			if opts.OnStderr != nil {
				opts.OnStderr(string(p))
			}
			stderr.Write(p)
		}}
	} else {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}

	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{Code: harness.ExecutionErrorTimeout, Message: "timeout:" + floatToString(optsTimeout(opts))})
	}
	if ctx.Err() == context.Canceled {
		return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{Code: harness.ExecutionErrorAborted, Message: "aborted"})
	}
	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return harness.Err[harness.ExecResult, *harness.ExecutionError](&harness.ExecutionError{Code: harness.ExecutionErrorSpawnError, Message: err.Error(), Cause: err})
		}
	}
	return harness.Ok[harness.ExecResult, *harness.ExecutionError](harness.ExecResult{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: exitCode})
}

func optsTimeout(opts *harness.ShellExecOptions) float64 {
	if opts != nil && opts.Timeout != nil {
		return *opts.Timeout
	}
	return 0
}

func floatToString(f float64) string {
	return time.Duration(f * float64(time.Second)).String()
}

func resolveTimeoutMs(opts *harness.ShellExecOptions) (*int, *harness.ExecutionError) {
	if opts == nil || opts.Timeout == nil {
		return nil, nil
	}
	timeout := *opts.Timeout
	if timeout <= 0 {
		return nil, &harness.ExecutionError{Code: harness.ExecutionErrorTimeout, Message: "Invalid timeout: must be a finite number of seconds"}
	}
	timeoutMs := int(timeout * 1000)
	if timeoutMs > maxTimeoutMs {
		return nil, &harness.ExecutionError{Code: harness.ExecutionErrorTimeout, Message: "Invalid timeout: maximum is " + itoa(maxTimeoutSeconds) + " seconds"}
	}
	return &timeoutMs, nil
}

func (e *NodeExecutionEnv) getShellEnv(opts *harness.ShellExecOptions) []string {
	inheritEnv := true
	if opts != nil {
		inheritEnv = opts.InheritEnv
	}
	envMap := map[string]string{}
	if inheritEnv {
		for _, kv := range os.Environ() {
			idx := strings.Index(kv, "=")
			if idx > 0 {
				envMap[kv[:idx]] = kv[idx+1:]
			}
		}
	}
	for k, v := range e.shellEnv {
		envMap[k] = v
	}
	if opts != nil {
		for k, v := range opts.Env {
			envMap[k] = v
		}
	}
	var out []string
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	return out
}

type shellConfig struct {
	shell            string
	args             []string
	commandTransport string
}

func (e *NodeExecutionEnv) getShellConfig() *shellConfig {
	if e.shellPath != "" {
		if _, err := os.Stat(e.shellPath); err == nil {
			return &shellConfig{shell: e.shellPath, args: []string{"-c"}}
		}
		return nil
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		return &shellConfig{shell: "/bin/bash", args: []string{"-c"}}
	}
	return &shellConfig{shell: "sh", args: []string{"-c"}}
}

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

type callbackWriter struct {
	fn func(p []byte)
}

func (w *callbackWriter) Write(p []byte) (int, error) {
	w.fn(p)
	return len(p), nil
}
