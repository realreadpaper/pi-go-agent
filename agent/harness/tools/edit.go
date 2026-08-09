package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness"
)

// EditToolInput is the input for the edit tool.
type EditToolInput struct {
	Path  string `json:"path"`
	Edits []Edit `json:"edits"`
}

// EditToolDetails is the details returned by the edit tool.
type EditToolDetails struct {
	Diff             string `json:"diff"`
	Patch            string `json:"patch"`
	FirstChangedLine *int   `json:"firstChangedLine,omitempty"`
}

// CreateEditTool creates the edit tool.
func CreateEditTool() agent.AgentTool {
	return agent.AgentTool{
		Name:        "edit",
		Label:       "edit",
		Description: "Edit a single file using exact text replacement. Every edits[].oldText must match a unique, non-overlapping region of the original file. If two changes affect the same block or nearby lines, merge them into one edit instead of emitting overlapping edits. Do not include large unchanged regions just to connect distant changes.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string", "description": "Path to the file to edit (relative or absolute)"},
				"edits": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"oldText": map[string]any{"type": "string", "description": "Exact text for one targeted replacement. It must be unique in the original file and must not overlap with any other edits[].oldText in the same call."},
							"newText": map[string]any{"type": "string", "description": "Replacement text for this targeted edit."},
						},
						"required": []any{"oldText", "newText"},
					},
				},
			},
			"required": []any{"path", "edits"},
		},
		PrepareArgs: func(args map[string]any) map[string]any {
			// Legacy support: if edits is a string, parse it; if oldText/newText
			// are present, merge them into edits.
			if editsStr, ok := args["edits"].(string); ok {
				var parsed []any
				if err := json.Unmarshal([]byte(editsStr), &parsed); err == nil {
					args["edits"] = parsed
				}
			}
			oldText, hasOld := args["oldText"].(string)
			newText, hasNew := args["newText"].(string)
			if hasOld && hasNew {
				edits, _ := args["edits"].([]any)
				edits = append(edits, map[string]any{"oldText": oldText, "newText": newText})
				args["edits"] = edits
				delete(args, "oldText")
				delete(args, "newText")
			}
			return args
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate agent.AgentToolUpdateCallback) (agent.AgentToolResult, error) {
			input := EditToolInput{}
			if p, ok := params["path"].(string); ok {
				input.Path = p
			}
			if editsArr, ok := params["edits"].([]any); ok {
				for _, e := range editsArr {
					if em, ok := e.(map[string]any); ok {
						edit := Edit{}
						if ot, ok := em["oldText"].(string); ok {
							edit.OldText = ot
						}
						if nt, ok := em["newText"].(string); ok {
							edit.NewText = nt
						}
						input.Edits = append(input.Edits, edit)
					}
				}
			}

			if len(input.Edits) == 0 {
				return agent.AgentToolResult{}, fmt.Errorf("Edit tool input is invalid. edits must contain at least one replacement.")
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
				info := env.FileInfo(absolutePath, ctx)
				if info.IsErr() {
					return agent.AgentToolResult{}, editAccessError(input.Path, info.Error())
				}
				if info.Value().Kind != harness.FileKindFile && info.Value().Kind != harness.FileKindSymlink {
					return agent.AgentToolResult{}, fmt.Errorf("Could not edit file: %s. Path is not a file.", input.Path)
				}

				readResult := env.ReadTextFile(absolutePath, ctx)
				if readResult.IsErr() {
					return agent.AgentToolResult{}, editAccessError(input.Path, readResult.Error())
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, fmt.Errorf("Operation aborted")
				}

				bom, text := StripBom(readResult.Value())
				originalEnding := DetectLineEnding(text)
				normalizedContent := NormalizeToLF(text)
				applied, err := ApplyEditsToNormalizedContent(normalizedContent, input.Edits, input.Path)
				if err != nil {
					return agent.AgentToolResult{}, err
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, fmt.Errorf("Operation aborted")
				}

				finalContent := bom + RestoreLineEndings(applied.NewContent, originalEnding)
				writeResult := env.WriteFile(absolutePath, []byte(finalContent), ctx)
				if writeResult.IsErr() {
					return agent.AgentToolResult{}, editAccessError(input.Path, writeResult.Error())
				}
				if ctx.Err() != nil {
					return agent.AgentToolResult{}, fmt.Errorf("Operation aborted")
				}

				diffResult := GenerateDiffString(applied.BaseContent, applied.NewContent)
				details := EditToolDetails{
					Diff:  diffResult.Diff,
					Patch: GenerateUnifiedPatch(input.Path, applied.BaseContent, applied.NewContent),
				}
				if diffResult.FirstChangedLine != nil {
					details.FirstChangedLine = diffResult.FirstChangedLine
				}
				return agent.AgentToolResult{
					Content: []agent.ContentBlock{agent.TextBlock(fmt.Sprintf("Successfully replaced %d block(s) in %s.", len(input.Edits), input.Path))},
					Details: details,
				}, nil
			})
		},
	}
}

func editAccessError(path string, err *harness.FileError) error {
	return fmt.Errorf("Could not edit file: %s. Error code: %s.", path, err.Code)
}
