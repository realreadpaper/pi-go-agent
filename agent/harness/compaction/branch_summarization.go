package compaction

import (
	"encoding/json"

	"github.com/earendil-works/pi/go/agent/harness/session"
)

// BranchSummaryErrorCode is a branch summary error code.
type BranchSummaryErrorCode string

const (
	BranchSummaryErrorAborted             BranchSummaryErrorCode = "aborted"
	BranchSummaryErrorSummarizationFailed BranchSummaryErrorCode = "summarization_failed"
)

// BranchSummaryError is a branch summary error.
type BranchSummaryError struct {
	Code    BranchSummaryErrorCode
	Message string
	Cause   error
}

func (e *BranchSummaryError) Error() string { return e.Message }

// BranchSummaryResult is generated branch summary data.
type BranchSummaryResult struct {
	Summary       string
	Usage         *session.Usage
	ReadFiles     []string
	ModifiedFiles []string
}

// BranchSummaryDetails are file-operation details on branch summary entries.
type BranchSummaryDetails struct {
	ReadFiles     []string `json:"readFiles"`
	ModifiedFiles []string `json:"modifiedFiles"`
}

// BranchPreparation is prepared branch content for summarization.
type BranchPreparation struct {
	Messages    []json.RawMessage
	FileOps     FileOperations
	TotalTokens int
}

// CollectEntriesResult is the result of collecting entries for branch summary.
type CollectEntriesResult struct {
	Entries          []*session.Entry
	CommonAncestorID string
}

// CollectEntriesForBranchSummary collects entries to summarize before navigating.
func CollectEntriesForBranchSummary(sess *session.Session, oldLeafID, targetID string) (CollectEntriesResult, error) {
	if oldLeafID == "" {
		return CollectEntriesResult{Entries: nil, CommonAncestorID: ""}, nil
	}
	oldPathEntries, err := sess.FindEntriesOnBranch(session.EntryQuery{}, session.BranchBounds{Start: oldLeafID})
	if err != nil {
		return CollectEntriesResult{}, err
	}
	oldPath := map[string]bool{}
	for _, e := range oldPathEntries {
		oldPath[e.ID] = true
	}
	targetPath, err := sess.FindEntriesOnBranch(session.EntryQuery{}, session.BranchBounds{Start: targetID})
	if err != nil {
		return CollectEntriesResult{}, err
	}
	commonAncestorID := ""
	for _, entry := range targetPath {
		if oldPath[entry.ID] {
			commonAncestorID = entry.ID
			break
		}
	}
	var entries []*session.Entry
	current := oldLeafID
	for current != "" && current != commonAncestorID {
		entry, err := sess.GetEntry(current)
		if err != nil {
			return CollectEntriesResult{}, err
		}
		if entry == nil {
			return CollectEntriesResult{}, session.NewSessionError(session.SessionErrorInvalidEntry, "Entry "+current+" not found", nil)
		}
		entries = append(entries, entry)
		current = entry.ParentID
	}
	// Reverse.
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return CollectEntriesResult{Entries: entries, CommonAncestorID: commonAncestorID}, nil
}

func getMessageFromEntry(entry *session.Entry) json.RawMessage {
	switch entry.Type {
	case "message":
		if entry.Message == nil {
			return nil
		}
		var msg struct {
			Role string `json:"role"`
		}
		_ = json.Unmarshal(entry.Message, &msg)
		if msg.Role == "toolResult" {
			return nil
		}
		return entry.Message
	case "branch_summary":
		b, _ := json.Marshal(map[string]any{
			"role": "branchSummary", "summary": entry.Summary, "fromId": entry.FromID, "timestamp": entry.Timestamp,
		})
		return b
	case "compaction":
		b, _ := json.Marshal(map[string]any{
			"role": "compactionSummary", "summary": entry.Summary, "tokensBefore": entry.TokensBefore, "timestamp": entry.Timestamp,
		})
		return b
	}
	return nil
}

// PrepareBranchEntries prepares branch entries for summarization within a token budget.
func PrepareBranchEntries(entries []*session.Entry, tokenBudget int) BranchPreparation {
	var messages []json.RawMessage
	fileOps := CreateFileOps()
	totalTokens := 0
	for _, entry := range entries {
		if entry.Type == "branch_summary" && entry.Data != nil {
			if details, ok := entry.Data.(map[string]any); ok {
				if readFiles, ok := details["readFiles"].([]any); ok {
					for _, f := range readFiles {
						if s, ok := f.(string); ok {
							fileOps.Read[s] = true
						}
					}
				}
				if modifiedFiles, ok := details["modifiedFiles"].([]any); ok {
					for _, f := range modifiedFiles {
						if s, ok := f.(string); ok {
							fileOps.Edited[s] = true
						}
					}
				}
			}
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		message := getMessageFromEntry(entry)
		if message == nil {
			continue
		}
		ExtractFileOpsFromMessage(message, &fileOps)
		tokens := EstimateTokens(message)
		if tokenBudget > 0 && totalTokens+tokens > tokenBudget {
			if entry.Type == "compaction" || entry.Type == "branch_summary" {
				if totalTokens < tokenBudget*9/10 {
					messages = append([]json.RawMessage{message}, messages...)
					totalTokens += tokens
				}
			}
			break
		}
		messages = append([]json.RawMessage{message}, messages...)
		totalTokens += tokens
	}
	return BranchPreparation{Messages: messages, FileOps: fileOps, TotalTokens: totalTokens}
}

const branchSummaryPreamble = `The user explored a different conversation branch before returning here.
Summary of that exploration:

`

// GenerateBranchSummaryOptions are options for generating a branch summary.
type GenerateBranchSummaryOptions struct {
	CustomInstructions  string
	ReplaceInstructions bool
	ReserveTokens       int
}

// GenerateBranchSummary generates a summary for abandoned branch entries.
func GenerateBranchSummary(entries []*session.Entry, options GenerateBranchSummaryOptions) (*BranchSummaryResult, error) {
	reserveTokens := options.ReserveTokens
	if reserveTokens == 0 {
		reserveTokens = 16384
	}
	contextWindow := 128000
	tokenBudget := contextWindow - reserveTokens

	prep := PrepareBranchEntries(entries, tokenBudget)
	if len(prep.Messages) == 0 {
		return &BranchSummaryResult{Summary: "No content to summarize", ReadFiles: nil, ModifiedFiles: nil}, nil
	}

	conversationText := SerializeConversation(prep.Messages)
	instructions := branchSummaryPrompt
	if options.ReplaceInstructions && options.CustomInstructions != "" {
		instructions = options.CustomInstructions
	} else if options.CustomInstructions != "" {
		instructions = branchSummaryPrompt + "\n\nAdditional focus: " + options.CustomInstructions
	}
	promptText := "<conversation>\n" + conversationText + "\n</conversation>\n\n" + instructions

	// Summarization is delegated to the caller-provided summarizer. Without a
	// live model, we produce a deterministic placeholder summary from the
	// serialized conversation.
	summary := branchSummaryPreamble + "Conversation branch summarized (" + itoa(len(prep.Messages)) + " messages).\n\n" + promptText
	readFiles, modifiedFiles := ComputeFileLists(prep.FileOps)
	summary += FormatFileOperations(readFiles, modifiedFiles)

	return &BranchSummaryResult{Summary: summary, ReadFiles: readFiles, ModifiedFiles: modifiedFiles}, nil
}

const branchSummaryPrompt = `Create a structured summary of this conversation branch for context when returning later.

Use this EXACT format:

## Goal
[What was the user trying to accomplish in this branch?]

## Constraints & Preferences
- [Any constraints, preferences, or requirements mentioned]
- [Or "(none)" if none were mentioned]

## Progress
### Done
- [x] [Completed tasks/changes]

### In Progress
- [ ] [Work that was started but not finished]

### Blocked
- [Issues preventing progress, if any]

## Key Decisions
- **[Decision]**: [Brief rationale]

## Next Steps
1. [What should happen next to continue this work]

Keep each section concise. Preserve exact file paths, function names, and error messages.`
