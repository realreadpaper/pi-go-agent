package harness

import (
	"context"
	"errors"
	"fmt"
)

// Result is the result of a fallible operation. Expected failures are returned
// as ok=false instead of thrown.
type Result[TValue any, TError any] struct {
	ok    bool
	value TValue
	error TError
}

// Ok returns a successful Result.
func Ok[TValue any, TError any](value TValue) Result[TValue, TError] {
	return Result[TValue, TError]{ok: true, value: value}
}

// Err returns a failed Result.
func Err[TValue any, TError any](err TError) Result[TValue, TError] {
	return Result[TValue, TError]{ok: false, error: err}
}

// IsOk reports whether the Result is successful.
func (r Result[TValue, TError]) IsOk() bool { return r.ok }

// IsErr reports whether the Result is a failure.
func (r Result[TValue, TError]) IsErr() bool { return !r.ok }

// Value returns the success value. Panics if the Result is a failure.
func (r Result[TValue, TError]) Value() TValue { return r.value }

// Error returns the failure error. Panics if the Result is a success.
func (r Result[TValue, TError]) Error() TError { return r.error }

// GetOrThrow returns the success value or panics with the failure error.
func GetOrThrow[TValue any, TError any](result Result[TValue, TError]) TValue {
	if !result.ok {
		panic(result.error)
	}
	return result.value
}

// GetOrUndefined returns the success value or the zero value. Only object
// values are allowed to avoid truthiness bugs with primitives.
func GetOrUndefined[TValue any, TError any](result Result[TValue, TError]) TValue {
	if !result.ok {
		var zero TValue
		return zero
	}
	return result.value
}

// ToError normalizes unknown thrown values into error instances.
func ToError(err error) error {
	if err == nil {
		return errors.New("unknown error")
	}
	return err
}

// FileKind is the kind of filesystem object as addressed by a FileSystem.
type FileKind string

const (
	FileKindFile      FileKind = "file"
	FileKindDirectory FileKind = "directory"
	FileKindSymlink   FileKind = "symlink"
)

// FileErrorCode is a stable, backend-independent file error code.
type FileErrorCode string

const (
	FileErrorAborted          FileErrorCode = "aborted"
	FileErrorNotFound         FileErrorCode = "not_found"
	FileErrorPermissionDenied FileErrorCode = "permission_denied"
	FileErrorNotDirectory     FileErrorCode = "not_directory"
	FileErrorIsDirectory      FileErrorCode = "is_directory"
	FileErrorInvalid          FileErrorCode = "invalid"
	FileErrorNotSupported     FileErrorCode = "not_supported"
	FileErrorUnknown          FileErrorCode = "unknown"
)

// FileError is an error returned by FileSystem file operations.
type FileError struct {
	Code    FileErrorCode
	Message string
	Path    string
	Cause   error
}

func (e *FileError) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Path)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *FileError) Unwrap() error { return e.Cause }

// ExecutionErrorCode is a stable, backend-independent execution error code.
type ExecutionErrorCode string

const (
	ExecutionErrorAborted          ExecutionErrorCode = "aborted"
	ExecutionErrorTimeout          ExecutionErrorCode = "timeout"
	ExecutionErrorShellUnavailable ExecutionErrorCode = "shell_unavailable"
	ExecutionErrorSpawnError       ExecutionErrorCode = "spawn_error"
	ExecutionErrorCallbackError    ExecutionErrorCode = "callback_error"
	ExecutionErrorUnknown          ExecutionErrorCode = "unknown"
)

// ExecutionError is an error returned by ExecutionEnv.Exec.
type ExecutionError struct {
	Code    ExecutionErrorCode
	Message string
	Cause   error
}

func (e *ExecutionError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *ExecutionError) Unwrap() error { return e.Cause }

// FileInfo is metadata for one filesystem object.
type FileInfo struct {
	Name    string
	Path    string
	Kind    FileKind
	Size    int64
	MtimeMs int64
}

// ReadLinesOptions are options for ReadTextLines.
type ReadLinesOptions struct {
	MaxLines    int
	AbortSignal context.Context
}

// CreateDirOptions are options for CreateDir.
type CreateDirOptions struct {
	Recursive   bool
	AbortSignal context.Context
}

// RemoveOptions are options for Remove.
type RemoveOptions struct {
	Recursive   bool
	Force       bool
	AbortSignal context.Context
}

// CreateTempFileOptions are options for CreateTempFile.
type CreateTempFileOptions struct {
	Prefix      string
	Suffix      string
	AbortSignal context.Context
}

// FileSystem is the filesystem capability used by the harness.
//
// Paths passed to methods may be absolute or relative to Cwd. Operation methods
// must never panic; all failures are encoded in the returned Result.
type FileSystem interface {
	// Cwd returns the current working directory for relative paths.
	Cwd() string
	// AbsolutePath returns an absolute addressed path without requiring it to
	// exist and without resolving symlinks.
	AbsolutePath(path string, ctx context.Context) Result[string, *FileError]
	// JoinPath joins path segments in the filesystem namespace.
	JoinPath(parts []string, ctx context.Context) Result[string, *FileError]
	// ReadTextFile reads a UTF-8 text file.
	ReadTextFile(path string, ctx context.Context) Result[string, *FileError]
	// ReadTextLines reads UTF-8 text lines, stopping once maxLines is reached.
	ReadTextLines(path string, opts *ReadLinesOptions) Result[[]string, *FileError]
	// ReadBinaryFile reads a binary file.
	ReadBinaryFile(path string, ctx context.Context) Result[[]byte, *FileError]
	// WriteFile creates or overwrites a file, creating parent directories.
	WriteFile(path string, content []byte, ctx context.Context) Result[struct{}, *FileError]
	// AppendFile creates or appends to a file, creating parent directories.
	AppendFile(path string, content []byte, ctx context.Context) Result[struct{}, *FileError]
	// RenameFile atomically renames a file, replacing the destination.
	RenameFile(sourcePath, destinationPath string, ctx context.Context) Result[struct{}, *FileError]
	// FileInfo returns metadata for the addressed path without following symlinks.
	FileInfo(path string, ctx context.Context) Result[FileInfo, *FileError]
	// ListDir lists direct children of a directory without following symlinks.
	ListDir(path string, ctx context.Context) Result[[]FileInfo, *FileError]
	// CanonicalPath returns the canonical path for an existing path, resolving symlinks.
	CanonicalPath(path string, ctx context.Context) Result[string, *FileError]
	// Exists returns false for missing paths.
	Exists(path string, ctx context.Context) Result[bool, *FileError]
	// CreateDir creates a directory. Defaults: recursive=true.
	CreateDir(path string, opts *CreateDirOptions) Result[struct{}, *FileError]
	// Remove removes a file or directory. Defaults: recursive=false, force=false.
	Remove(path string, opts *RemoveOptions) Result[struct{}, *FileError]
	// CreateTempDir creates a temporary directory and returns its absolute path.
	CreateTempDir(prefix string, ctx context.Context) Result[string, *FileError]
	// CreateTempFile creates a temporary file and returns its absolute path.
	CreateTempFile(opts *CreateTempFileOptions) Result[string, *FileError]
	// Cleanup releases filesystem resources. Must be best-effort.
	Cleanup() error
}

// ShellExecOptions are options for Shell.Exec.
type ShellExecOptions struct {
	// Cwd is the working directory for the command. Defaults to ExecutionEnv.Cwd.
	Cwd string
	// Env are environment variables for the command.
	Env map[string]string
	// InheritEnv controls whether to inherit the execution environment's defaults. Defaults to true.
	InheritEnv bool
	// Timeout is the timeout in seconds. Defaults to no timeout.
	Timeout *float64
	// AbortSignal is used to terminate the command.
	AbortSignal context.Context
	// OnStdout is called with stdout chunks as they are produced.
	OnStdout func(chunk string)
	// OnStderr is called with stderr chunks as they are produced.
	OnStderr func(chunk string)
}

// ExecResult is the result of a shell command execution.
type ExecResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Shell is the shell execution capability used by the harness.
type Shell interface {
	// Exec executes a shell command in FileSystem.Cwd unless options.Cwd is provided.
	Exec(command string, opts *ShellExecOptions) Result[ExecResult, *ExecutionError]
	// Cleanup releases shell resources. Must be best-effort.
	Cleanup() error
}

// ExecutionEnv is the filesystem and process execution environment used by the harness.
type ExecutionEnv interface {
	FileSystem
	Shell
}
