package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/utils"
)

const (
	maxTimeoutSeconds    = 2147483647 / 1000
	bashUpdateThrottleMs = 100
)

// BashToolInput is the input for the bash tool.
type BashToolInput struct {
	Command string   `json:"command"`
	Timeout *float64 `json:"timeout,omitempty"`
}

// BashToolDetails is the details returned by the bash tool.
type BashToolDetails struct {
	Truncation     *utils.TruncationResult `json:"truncation,omitempty"`
	FullOutputPath string                  `json:"fullOutputPath,omitempty"`
}

// BashExecution describes a bash execution.
type BashExecution struct {
	Command    string
	Cwd        string
	Env        map[string]string
	InheritEnv bool
}

// BashPrepare is a hook to prepare a bash execution.
type BashPrepare func(execution *BashExecution, ctx context.Context) error

// BashToolOptions are options for the bash tool.
type BashToolOptions struct {
	CommandPrefix string
	Prepare       BashPrepare
}

// CreateBashTool creates the bash tool.
func CreateBashTool(options *BashToolOptions) agent.AgentTool {
	return agent.AgentTool{
		Name:        "bash",
		Label:       "bash",
		Description: fmt.Sprintf("Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated to last %d lines or %dKB (whichever is hit first). If truncated, full output is saved to a temp file. Optionally provide a timeout in seconds.", utils.DefaultMaxLines, utils.DefaultMaxBytes/1024),
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command": map[string]any{"type": "string", "description": "Bash command to execute"},
				"timeout": map[string]any{"type": "number", "description": "Timeout in seconds (optional, no default timeout)"},
			},
			"required": []any{"command"},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate agent.AgentToolUpdateCallback) (agent.AgentToolResult, error) {
			input := BashToolInput{}
			if c, ok := params["command"].(string); ok {
				input.Command = c
			}
			if t, ok := params["timeout"].(float64); ok {
				input.Timeout = &t
			}
			if err := validateTimeout(input.Timeout); err != nil {
				return agent.AgentToolResult{}, err
			}

			env := EnvFromContext(ctx)
			execution := BashExecution{
				Command:    input.Command,
				Cwd:        env.Cwd(),
				Env:        map[string]string{},
				InheritEnv: true,
			}
			if options != nil && options.CommandPrefix != "" {
				execution.Command = options.CommandPrefix + "\n" + input.Command
			}
			if options != nil && options.Prepare != nil {
				if err := options.Prepare(&execution, ctx); err != nil {
					return agent.AgentToolResult{}, err
				}
			}

			var getLatestProgress func() utils.ShellCaptureProgress
			updateDirty := false
			lastUpdateAt := time.Now().UnixMilli()
			var updateTimer *time.Timer

			emitOutputUpdate := func() {
				if onUpdate == nil || !updateDirty || getLatestProgress == nil {
					return
				}
				updateDirty = false
				lastUpdateAt = time.Now().UnixMilli()
				progress := getLatestProgress()
				details := BashToolDetails{}
				if progress.Truncation.Truncated {
					details.Truncation = &progress.Truncation
				}
				details.FullOutputPath = progress.FullOutputPath
				onUpdate(agent.AgentToolResult{
					Content: []agent.ContentBlock{agent.TextBlock(progress.Output)},
					Details: details,
				})
			}
			clearUpdateTimer := func() {
				if updateTimer != nil {
					updateTimer.Stop()
					updateTimer = nil
				}
			}
			scheduleOutputUpdate := func() {
				if onUpdate == nil {
					return
				}
				updateDirty = true
				delay := bashUpdateThrottleMs - (time.Now().UnixMilli() - lastUpdateAt)
				if delay <= 0 {
					clearUpdateTimer()
					emitOutputUpdate()
					return
				}
				if updateTimer == nil {
					updateTimer = time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
						updateTimer = nil
						emitOutputUpdate()
					})
				}
			}

			if onUpdate != nil {
				onUpdate(agent.AgentToolResult{Content: []agent.ContentBlock{}, Details: nil})
			}

			capture := utils.ExecuteShellWithCapture(env, execution.Command, &utils.ShellCaptureOptions{
				Cwd:                   execution.Cwd,
				Env:                   execution.Env,
				InheritEnv:            execution.InheritEnv,
				Timeout:               input.Timeout,
				AbortSignal:           ctx,
				ReturnExecutionErrors: true,
				OnChunk: func(_ string, getProgress func() utils.ShellCaptureProgress) {
					getLatestProgress = getProgress
					scheduleOutputUpdate()
				},
			})
			clearUpdateTimer()
			if capture.IsErr() {
				return agent.AgentToolResult{}, capture.Error()
			}
			result := capture.Value()
			getLatestProgress = func() utils.ShellCaptureProgress {
				return utils.ShellCaptureProgress{
					Output: result.Output, Truncation: result.Truncation, FullOutputPath: result.FullOutputPath, LastLineBytes: result.LastLineBytes,
				}
			}
			updateDirty = true
			emitOutputUpdate()

			outputText := result.Output
			var details *BashToolDetails
			if result.Truncation.Truncated {
				details = &BashToolDetails{Truncation: &result.Truncation, FullOutputPath: result.FullOutputPath}
				startLine := result.Truncation.TotalLines - result.Truncation.OutputLines + 1
				endLine := result.Truncation.TotalLines
				if result.Truncation.LastLinePartial {
					lastLineSize := utils.FormatSize(result.LastLineBytes)
					outputText += fmt.Sprintf("\n\n[Showing last %s of line %d (line is %s). Full output: %s]", utils.FormatSize(result.Truncation.OutputBytes), endLine, lastLineSize, result.FullOutputPath)
				} else if result.Truncation.TruncatedBy == "lines" {
					outputText += fmt.Sprintf("\n\n[Showing lines %d-%d of %d. Full output: %s]", startLine, endLine, result.Truncation.TotalLines, result.FullOutputPath)
				} else {
					outputText += fmt.Sprintf("\n\n[Showing lines %d-%d of %d (%s limit). Full output: %s]", startLine, endLine, result.Truncation.TotalLines, utils.FormatSize(utils.DefaultMaxBytes), result.FullOutputPath)
				}
			}

			appendStatus := func(status string) string {
				if outputText != "" {
					return outputText + "\n\n" + status
				}
				return status
			}
			if result.Cancelled {
				return agent.AgentToolResult{}, fmt.Errorf("%s", appendStatus("Command aborted"))
			}
			if result.ExecutionError != nil && result.ExecutionError.Code == harness.ExecutionErrorTimeout {
				return agent.AgentToolResult{}, fmt.Errorf("%s", appendStatus(fmt.Sprintf("Command timed out after %v seconds", timeoutValue(input.Timeout))))
			}
			if result.ExecutionError != nil {
				return agent.AgentToolResult{}, result.ExecutionError
			}
			if result.ExitCode != nil && *result.ExitCode != 0 {
				return agent.AgentToolResult{}, fmt.Errorf("%s", appendStatus(fmt.Sprintf("Command exited with code %d", *result.ExitCode)))
			}
			text := outputText
			if text == "" {
				text = "(no output)"
			}
			return agent.AgentToolResult{Content: []agent.ContentBlock{agent.TextBlock(text)}, Details: details}, nil
		},
	}
}

func validateTimeout(timeout *float64) error {
	if timeout == nil {
		return nil
	}
	if *timeout <= 0 {
		return fmt.Errorf("Invalid timeout: must be a finite number of seconds")
	}
	if *timeout > maxTimeoutSeconds {
		return fmt.Errorf("Invalid timeout: maximum is %d seconds", maxTimeoutSeconds)
	}
	return nil
}

func timeoutValue(t *float64) float64 {
	if t == nil {
		return 0
	}
	return *t
}
