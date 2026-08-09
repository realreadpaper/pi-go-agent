package tools

import (
	"context"
	"fmt"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness"
)

// WriteToolInput is the input for the write tool.
type WriteToolInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// CreateWriteTool creates the write tool.
func CreateWriteTool() agent.AgentTool {
	return agent.AgentTool{
		Name:        "write",
		Label:       "write",
		Description: "Write content to a file. Creates the file if it doesn't exist, overwrites if it does. Automatically creates parent directories.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string", "description": "Path to the file to write (relative or absolute)"},
				"content": map[string]any{"type": "string", "description": "Content to write to the file"},
			},
			"required": []any{"path", "content"},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate agent.AgentToolUpdateCallback) (agent.AgentToolResult, error) {
			input := WriteToolInput{}
			if p, ok := params["path"].(string); ok {
				input.Path = p
			}
			if c, ok := params["content"].(string); ok {
				input.Content = c
			}

			env := EnvFromContext(ctx)
			absolutePath, err := ResolveToolPath(env, input.Path, ctx)
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			return WithFileMutationQueue(env, absolutePath, func() (agent.AgentToolResult, error) {
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, fmt.Errorf("Operation aborted")
				}
				harness.GetOrThrow(env.WriteFile(absolutePath, []byte(input.Content), ctx))
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, fmt.Errorf("Operation aborted")
				}
				return agent.AgentToolResult{
					Content: []agent.ContentBlock{agent.TextBlock(fmt.Sprintf("Successfully wrote %d bytes to %s", len(input.Content), input.Path))},
					Details: nil,
				}, nil
			})
		},
	}
}
