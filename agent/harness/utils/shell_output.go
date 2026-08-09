package utils

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/earendil-works/pi/go/agent/harness"
)

// ShellCaptureProgress is the progress of a shell capture.
type ShellCaptureProgress struct {
	Output         string
	Truncation     TruncationResult
	FullOutputPath string
	LastLineBytes  int
}

// ShellCaptureOptions are options for ExecuteShellWithCapture.
type ShellCaptureOptions struct {
	Cwd                   string
	Env                   map[string]string
	InheritEnv            bool
	Timeout               *float64
	AbortSignal           context.Context
	OnChunk               func(chunk string, getProgress func() ShellCaptureProgress)
	ReturnExecutionErrors bool
}

// ShellCaptureResult is the result of a shell capture.
type ShellCaptureResult struct {
	Output         string
	Truncation     TruncationResult
	FullOutputPath string
	LastLineBytes  int
	ExitCode       *int
	Cancelled      bool
	Truncated      bool
	ExecutionError *harness.ExecutionError
}

// SanitizeBinaryOutput removes control characters from output.
func SanitizeBinaryOutput(str string) string {
	var sb strings.Builder
	for _, r := range str {
		if r == 0x09 || r == 0x0a || r == 0x0d {
			sb.WriteRune(r)
			continue
		}
		if r <= 0x1f {
			continue
		}
		if r >= 0xfff9 && r <= 0xfffb {
			continue
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// ExecuteShellWithCapture executes a shell command and captures output with
// tail truncation and optional full-output persistence.
func ExecuteShellWithCapture(env harness.ExecutionEnv, command string, options *ShellCaptureOptions) harness.Result[ShellCaptureResult, *harness.ExecutionError] {
	tailOutput := ""
	maxOutputBytes := DefaultMaxBytes * 2

	totalBytes := 0
	completedLines := 0
	hasOpenLine := false
	currentLineBytes := 0
	fullOutputPath := ""
	fullOutputRequested := false
	acceptingOutput := true
	var captureError *harness.ExecutionError

	appendFullOutput := func(text string) {
		if !fullOutputRequested || captureError != nil {
			return
		}
		if fullOutputPath == "" {
			captureError = &harness.ExecutionError{Code: harness.ExecutionErrorUnknown, Message: "Full output path was not created"}
			return
		}
		res := env.AppendFile(fullOutputPath, []byte(text), nil)
		if res.IsErr() {
			captureError = &harness.ExecutionError{Code: harness.ExecutionErrorUnknown, Message: res.Error().Message}
		}
	}

	ensureFullOutputFile := func(initialContent string) {
		if fullOutputRequested || captureError != nil {
			return
		}
		fullOutputRequested = true
		tempFile := env.CreateTempFile(&harness.CreateTempFileOptions{Prefix: "bash-", Suffix: ".log"})
		if tempFile.IsErr() {
			captureError = &harness.ExecutionError{Code: harness.ExecutionErrorUnknown, Message: tempFile.Error().Message}
			return
		}
		fullOutputPath = tempFile.Value()
		res := env.AppendFile(fullOutputPath, []byte(initialContent), nil)
		if res.IsErr() {
			captureError = &harness.ExecutionError{Code: harness.ExecutionErrorUnknown, Message: res.Error().Message}
		}
	}

	createProgress := func() ShellCaptureProgress {
		tailTruncation := TruncateTail(tailOutput, TruncationOptions{})
		totalLines := completedLines
		if hasOpenLine {
			totalLines++
		}
		truncated := totalLines > DefaultMaxLines || totalBytes > DefaultMaxBytes
		truncatedBy := ""
		if truncated {
			if tailTruncation.TruncatedBy != "" {
				truncatedBy = tailTruncation.TruncatedBy
			} else if totalBytes > DefaultMaxBytes {
				truncatedBy = "bytes"
			} else {
				truncatedBy = "lines"
			}
		}
		truncation := tailTruncation
		truncation.Truncated = truncated
		truncation.TruncatedBy = truncatedBy
		truncation.TotalLines = totalLines
		truncation.TotalBytes = totalBytes
		output := tailOutput
		if truncated {
			output = truncation.Content
		}
		return ShellCaptureProgress{Output: output, Truncation: truncation, FullOutputPath: fullOutputPath, LastLineBytes: currentLineBytes}
	}

	onChunk := func(chunk string) {
		if !acceptingOutput {
			return
		}
		text := SanitizeBinaryOutput(chunk)
		text = strings.ReplaceAll(text, "\r", "")
		textBytes := len(text)
		totalBytes += textBytes
		newlineCount := strings.Count(text, "\n")
		completedLines += newlineCount
		lastNewline := strings.LastIndex(text, "\n")
		if lastNewline >= 0 {
			trailingText := text[lastNewline+1:]
			currentLineBytes = len(trailingText)
			hasOpenLine = len(trailingText) > 0
		} else if len(text) > 0 {
			currentLineBytes += textBytes
			hasOpenLine = true
		}

		tailOutput += text
		totalLines := completedLines
		if hasOpenLine {
			totalLines++
		}
		if (totalBytes > DefaultMaxBytes || totalLines > DefaultMaxLines) && !fullOutputRequested {
			ensureFullOutputFile(tailOutput)
		} else if fullOutputRequested {
			appendFullOutput(text)
		}
		tailOutput = trimToLastUtf8Bytes(tailOutput, maxOutputBytes)
		if options != nil && options.OnChunk != nil {
			options.OnChunk(text, createProgress)
		}
	}

	execOpts := &harness.ShellExecOptions{
		Cwd:         "",
		Env:         nil,
		InheritEnv:  true,
		Timeout:     nil,
		AbortSignal: nil,
		OnStdout:    onChunk,
		OnStderr:    onChunk,
	}
	if options != nil {
		execOpts.Cwd = options.Cwd
		execOpts.Env = options.Env
		execOpts.InheritEnv = options.InheritEnv
		execOpts.Timeout = options.Timeout
		execOpts.AbortSignal = options.AbortSignal
	}

	result := env.Exec(command, execOpts)
	acceptingOutput = false
	progress := createProgress()
	if progress.Truncation.Truncated && !fullOutputRequested {
		ensureFullOutputFile(tailOutput)
	}
	if captureError != nil {
		return harness.Err[ShellCaptureResult, *harness.ExecutionError](captureError)
	}
	progress = createProgress()

	if result.IsErr() {
		if result.Error().Code == harness.ExecutionErrorAborted || (options != nil && options.AbortSignal != nil && options.AbortSignal.Err() != nil) {
			return harness.Ok[ShellCaptureResult, *harness.ExecutionError](ShellCaptureResult{
				Output: progress.Output, Truncation: progress.Truncation, FullOutputPath: progress.FullOutputPath,
				LastLineBytes: progress.LastLineBytes, ExitCode: nil, Cancelled: true, Truncated: progress.Truncation.Truncated,
			})
		}
		if options != nil && options.ReturnExecutionErrors {
			return harness.Ok[ShellCaptureResult, *harness.ExecutionError](ShellCaptureResult{
				Output: progress.Output, Truncation: progress.Truncation, FullOutputPath: progress.FullOutputPath,
				LastLineBytes: progress.LastLineBytes, ExitCode: nil, Cancelled: false, Truncated: progress.Truncation.Truncated,
				ExecutionError: result.Error(),
			})
		}
		return harness.Err[ShellCaptureResult, *harness.ExecutionError](result.Error())
	}

	cancelled := options != nil && options.AbortSignal != nil && options.AbortSignal.Err() != nil
	exitCode := result.Value().ExitCode
	if cancelled {
		exitCode = 0
	}
	return harness.Ok[ShellCaptureResult, *harness.ExecutionError](ShellCaptureResult{
		Output: progress.Output, Truncation: progress.Truncation, FullOutputPath: progress.FullOutputPath,
		LastLineBytes: progress.LastLineBytes, ExitCode: &exitCode, Cancelled: cancelled, Truncated: progress.Truncation.Truncated,
	})
}

func trimToLastUtf8Bytes(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	start := len(text) - maxBytes
	// Adjust to a rune boundary.
	for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	return text[start:]
}
