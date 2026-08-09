package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/utils"
)

// ReadToolInput is the input for the read tool.
type ReadToolInput struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset,omitempty"`
	Limit  *int   `json:"limit,omitempty"`
}

// ReadToolDetails is the details returned by the read tool.
type ReadToolDetails struct {
	Truncation *utils.TruncationResult `json:"truncation,omitempty"`
}

// ReadImageProcessorResult is the result of an image processor.
type ReadImageProcessorResult struct {
	OK       bool
	Data     string
	MimeType string
	Hints    []string
	Message  string
}

// ReadImageProcessor converts/resizes image bytes.
type ReadImageProcessor func(bytes []byte, mimeType string, autoResizeImages bool) ReadImageProcessorResult

// ReadToolOptions are options for the read tool.
type ReadToolOptions struct {
	AutoResizeImages bool
	ImageProcessor   ReadImageProcessor
}

// CreateReadTool creates the read tool.
func CreateReadTool(options *ReadToolOptions) agent.AgentTool {
	autoResize := true
	if options != nil {
		autoResize = options.AutoResizeImages
	}
	return agent.AgentTool{
		Name:        "read",
		Label:       "read",
		Description: fmt.Sprintf("Read the contents of a file. Supports text files and images (jpg, png, gif, webp, bmp). Images are sent as attachments. For text files, output is truncated to %d lines or %dKB (whichever is hit first). Use offset/limit for large files. When you need the full file, continue with offset until complete.", utils.DefaultMaxLines, utils.DefaultMaxBytes/1024),
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":   map[string]any{"type": "string", "description": "Path to the file to read (relative or absolute)"},
				"offset": map[string]any{"type": "number", "description": "Line number to start reading from (1-indexed)"},
				"limit":  map[string]any{"type": "number", "description": "Maximum number of lines to read"},
			},
		},
		Execute: func(ctx context.Context, toolCallID string, params map[string]any, onUpdate agent.AgentToolUpdateCallback) (agent.AgentToolResult, error) {
			input := ReadToolInput{}
			if p, ok := params["path"].(string); ok {
				input.Path = p
			}
			if o, ok := params["offset"].(float64); ok {
				off := int(o)
				input.Offset = &off
			}
			if l, ok := params["limit"].(float64); ok {
				lim := int(l)
				input.Limit = &lim
			}

			env := EnvFromContext(ctx)
			absolutePath, err := ResolveReadToolPath(env, input.Path, ctx)
			if err != nil {
				return agent.AgentToolResult{}, err
			}
			bytes := harness.GetOrThrow(env.ReadBinaryFile(absolutePath, ctx))
			mimeType := DetectSupportedImageMimeType(bytes)
			if mimeType != "" {
				if options != nil && options.ImageProcessor != nil {
					processed := options.ImageProcessor(bytes, mimeType, autoResize)
					if !processed.OK {
						return agent.AgentToolResult{
							Content: []agent.ContentBlock{agent.TextBlock(fmt.Sprintf("Read image file [%s]\n%s", mimeType, processed.Message))},
							Details: nil,
						}, nil
					}
					hints := ""
					if len(processed.Hints) > 0 {
						hints = "\n" + strings.Join(processed.Hints, "\n")
					}
					return agent.AgentToolResult{
						Content: []agent.ContentBlock{
							agent.TextBlock(fmt.Sprintf("Read image file [%s]%s", processed.MimeType, hints)),
							agent.ImageBlock(processed.Data, processed.MimeType),
						},
						Details: nil,
					}, nil
				}
				if mimeType == "image/bmp" {
					return agent.AgentToolResult{
						Content: []agent.ContentBlock{agent.TextBlock("Read image file [image/bmp]\n[Image omitted: configure an imageProcessor to convert BMP images.]")},
						Details: nil,
					}, nil
				}
				return agent.AgentToolResult{
					Content: []agent.ContentBlock{
						agent.TextBlock(fmt.Sprintf("Read image file [%s]", mimeType)),
						agent.ImageBlock(base64.StdEncoding.EncodeToString(bytes), mimeType),
					},
					Details: nil,
				}, nil
			}

			textContent := string(bytes)
			allLines := strings.Split(textContent, "\n")
			totalFileLines := len(allLines)
			startLine := 0
			if input.Offset != nil {
				startLine = *input.Offset - 1
				if startLine < 0 {
					startLine = 0
				}
			}
			startLineDisplay := startLine + 1
			if startLine >= len(allLines) {
				return agent.AgentToolResult{}, fmt.Errorf("Offset %d is beyond end of file (%d lines total)", input.Offset, len(allLines))
			}

			var selectedContent string
			var userLimitedLines *int
			if input.Limit != nil {
				endLine := startLine + *input.Limit
				if endLine > len(allLines) {
					endLine = len(allLines)
				}
				selectedContent = strings.Join(allLines[startLine:endLine], "\n")
				lim := endLine - startLine
				userLimitedLines = &lim
			} else {
				selectedContent = strings.Join(allLines[startLine:], "\n")
			}

			truncation := utils.TruncateHead(selectedContent, utils.TruncationOptions{})
			var outputText string
			var details *ReadToolDetails
			if truncation.FirstLineExceedsLimit {
				firstLineSize := utils.FormatSize(len(allLines[startLine]))
				outputText = fmt.Sprintf("[Line %d is %s, exceeds %s limit. Use bash: sed -n '%dp' %s | head -c %d]", startLineDisplay, firstLineSize, utils.FormatSize(utils.DefaultMaxBytes), startLineDisplay, input.Path, utils.DefaultMaxBytes)
				details = &ReadToolDetails{Truncation: &truncation}
			} else if truncation.Truncated {
				endLineDisplay := startLineDisplay + truncation.OutputLines - 1
				nextOffset := endLineDisplay + 1
				outputText = truncation.Content
				if truncation.TruncatedBy == "lines" {
					outputText += fmt.Sprintf("\n\n[Showing lines %d-%d of %d. Use offset=%d to continue.]", startLineDisplay, endLineDisplay, totalFileLines, nextOffset)
				} else {
					outputText += fmt.Sprintf("\n\n[Showing lines %d-%d of %d (%s limit). Use offset=%d to continue.]", startLineDisplay, endLineDisplay, totalFileLines, utils.FormatSize(utils.DefaultMaxBytes), nextOffset)
				}
				details = &ReadToolDetails{Truncation: &truncation}
			} else if userLimitedLines != nil && startLine+*userLimitedLines < len(allLines) {
				remaining := len(allLines) - (startLine + *userLimitedLines)
				nextOffset := startLine + *userLimitedLines + 1
				outputText = fmt.Sprintf("%s\n\n[%d more lines in file. Use offset=%d to continue.]", truncation.Content, remaining, nextOffset)
			} else {
				outputText = truncation.Content
			}

			return agent.AgentToolResult{
				Content: []agent.ContentBlock{agent.TextBlock(outputText)},
				Details: details,
			}, nil
		},
	}
}
