package compaction

import (
	"encoding/json"
	"sort"
	"strings"
)

// FileOperations tracks file paths touched by a session branch or compaction range.
type FileOperations struct {
	Read    map[string]bool
	Written map[string]bool
	Edited  map[string]bool
}

// CreateFileOps creates an empty file-operation accumulator.
func CreateFileOps() FileOperations {
	return FileOperations{Read: map[string]bool{}, Written: map[string]bool{}, Edited: map[string]bool{}}
}

// ExtractFileOpsFromMessage adds file operations from assistant tool calls.
func ExtractFileOpsFromMessage(message json.RawMessage, fileOps *FileOperations) {
	var msg struct {
		Role    string `json:"role"`
		Content []struct {
			Type      string         `json:"type"`
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"content"`
	}
	if err := json.Unmarshal(message, &msg); err != nil {
		return
	}
	if msg.Role != "assistant" {
		return
	}
	for _, block := range msg.Content {
		if block.Type != "toolCall" {
			continue
		}
		path, _ := block.Arguments["path"].(string)
		if path == "" {
			continue
		}
		switch block.Name {
		case "read":
			fileOps.Read[path] = true
		case "write":
			fileOps.Written[path] = true
		case "edit":
			fileOps.Edited[path] = true
		}
	}
}

// ComputeFileLists computes sorted read-only and modified file lists.
func ComputeFileLists(fileOps FileOperations) (readFiles, modifiedFiles []string) {
	modified := map[string]bool{}
	for f := range fileOps.Edited {
		modified[f] = true
	}
	for f := range fileOps.Written {
		modified[f] = true
	}
	for f := range fileOps.Read {
		if !modified[f] {
			readFiles = append(readFiles, f)
		}
	}
	for f := range modified {
		modifiedFiles = append(modifiedFiles, f)
	}
	sort.Strings(readFiles)
	sort.Strings(modifiedFiles)
	return readFiles, modifiedFiles
}

// FormatFileOperations formats file lists as summary metadata tags.
func FormatFileOperations(readFiles, modifiedFiles []string) string {
	var sections []string
	if len(readFiles) > 0 {
		sections = append(sections, "<read-files>\n"+strings.Join(readFiles, "\n")+"\n</read-files>")
	}
	if len(modifiedFiles) > 0 {
		sections = append(sections, "<modified-files>\n"+strings.Join(modifiedFiles, "\n")+"\n</modified-files>")
	}
	if len(sections) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(sections, "\n\n")
}

const toolResultMaxChars = 2000

func safeJSONStringify(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[unserializable]"
	}
	return string(b)
}

func truncateForSummary(text string, maxChars int) string {
	if len(text) <= maxChars {
		return text
	}
	truncatedChars := len(text) - maxChars
	return text[:maxChars] + "\n\n[... " + itoa(truncatedChars) + " more characters truncated]"
}

// SerializeConversation serializes LLM messages to plain text for summarization prompts.
func SerializeConversation(messages []json.RawMessage) string {
	var parts []string
	for _, raw := range messages {
		var msg struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		switch msg.Role {
		case "user":
			content := contentText(msg.Content, "")
			if content != "" {
				parts = append(parts, "[User]: "+content)
			}
		case "assistant":
			var blocks []struct {
				Type      string         `json:"type"`
				Text      string         `json:"text"`
				Thinking  string         `json:"thinking"`
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			_ = json.Unmarshal(msg.Content, &blocks)
			var thinkingParts, toolCalls []string
			hasText := false
			for _, block := range blocks {
				switch block.Type {
				case "thinking":
					thinkingParts = append(thinkingParts, block.Thinking)
				case "toolCall":
					var argsParts []string
					for k, v := range block.Arguments {
						argsParts = append(argsParts, k+"="+safeJSONStringify(v))
					}
					toolCalls = append(toolCalls, block.Name+"("+strings.Join(argsParts, ", ")+")")
				case "text":
					hasText = true
				}
			}
			if len(thinkingParts) > 0 {
				parts = append(parts, "[Assistant thinking]: "+strings.Join(thinkingParts, "\n"))
			}
			if hasText {
				parts = append(parts, "[Assistant]: "+contentText(msg.Content, ""))
			}
			if len(toolCalls) > 0 {
				parts = append(parts, "[Assistant tool calls]: "+strings.Join(toolCalls, "; "))
			}
		case "toolResult":
			content := contentText(msg.Content, "")
			if content != "" {
				parts = append(parts, "[Tool result]: "+truncateForSummary(content, toolResultMaxChars))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func contentText(raw json.RawMessage, fallback ...string) string {
	// Try string content first.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	// Try content blocks.
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var sb strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				sb.WriteString(b.Text)
			}
		}
		if sb.Len() > 0 {
			return sb.String()
		}
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return ""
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
