package compaction

import (
	"encoding/json"
	"math"

	"github.com/earendil-works/pi/go/agent/harness/session"
)

// CompactionSettings are compaction thresholds and retention settings.
type CompactionSettings struct {
	Enabled          bool
	ReserveTokens    int
	KeepRecentTokens int
}

// DefaultCompactionSettings are the default settings used by the harness.
var DefaultCompactionSettings = CompactionSettings{
	Enabled: true, ReserveTokens: 16384, KeepRecentTokens: 20000,
}

// CompactionErrorCode is a compaction error code.
type CompactionErrorCode string

const (
	CompactionErrorAborted             CompactionErrorCode = "aborted"
	CompactionErrorSummarizationFailed CompactionErrorCode = "summarization_failed"
)

// CompactionError is a compaction error.
type CompactionError struct {
	Code    CompactionErrorCode
	Message string
	Cause   error
}

func (e *CompactionError) Error() string { return e.Message }

// CalculateContextTokens calculates total context tokens from usage.
func CalculateContextTokens(usage session.Usage) int {
	if usage.TotalTokens > 0 {
		return usage.TotalTokens
	}
	return usage.Input + usage.Output + usage.CacheRead + usage.CacheWrite
}

// GetLastAssistantUsage returns usage from the last valid assistant message.
func GetLastAssistantUsage(entries []*session.Entry) *session.Usage {
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if entry.Type != "message" || entry.Message == nil {
			continue
		}
		var msg struct {
			Role       string         `json:"role"`
			StopReason string         `json:"stopReason"`
			Usage      *session.Usage `json:"usage"`
		}
		_ = json.Unmarshal(entry.Message, &msg)
		if msg.Role == "assistant" && msg.StopReason != "aborted" && msg.StopReason != "error" && msg.Usage != nil && CalculateContextTokens(*msg.Usage) > 0 {
			return msg.Usage
		}
	}
	return nil
}

// ContextUsageEstimate is an estimated context-token usage for a message list.
type ContextUsageEstimate struct {
	Tokens         int
	UsageTokens    int
	TrailingTokens int
	LastUsageIndex int
}

// EstimateContextTokens estimates context tokens for messages.
func EstimateContextTokens(messages []json.RawMessage) ContextUsageEstimate {
	usageInfo := getLastAssistantUsageInfo(messages)
	if usageInfo == nil {
		estimated := 0
		for _, m := range messages {
			estimated += EstimateTokens(m)
		}
		return ContextUsageEstimate{Tokens: estimated, UsageTokens: 0, TrailingTokens: estimated, LastUsageIndex: -1}
	}
	usageTokens := CalculateContextTokens(*usageInfo.usage)
	trailingTokens := 0
	for i := usageInfo.index + 1; i < len(messages); i++ {
		trailingTokens += EstimateTokens(messages[i])
	}
	return ContextUsageEstimate{Tokens: usageTokens + trailingTokens, UsageTokens: usageTokens, TrailingTokens: trailingTokens, LastUsageIndex: usageInfo.index}
}

func getLastAssistantUsageInfo(messages []json.RawMessage) *struct {
	usage *session.Usage
	index int
} {
	for i := len(messages) - 1; i >= 0; i-- {
		var msg struct {
			Role       string         `json:"role"`
			StopReason string         `json:"stopReason"`
			Usage      *session.Usage `json:"usage"`
		}
		_ = json.Unmarshal(messages[i], &msg)
		if msg.Role == "assistant" && msg.StopReason != "aborted" && msg.StopReason != "error" && msg.Usage != nil && CalculateContextTokens(*msg.Usage) > 0 {
			return &struct {
				usage *session.Usage
				index int
			}{usage: msg.Usage, index: i}
		}
	}
	return nil
}

// ShouldCompact returns whether context usage exceeds the compaction threshold.
func ShouldCompact(contextTokens, contextWindow int, settings CompactionSettings) bool {
	if !settings.Enabled {
		return false
	}
	return contextTokens > contextWindow-settings.ReserveTokens
}

const estimatedImageChars = 4800

// EstimateTokens estimates the token count for one message.
func EstimateTokens(message json.RawMessage) int {
	var msg struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Command string          `json:"command"`
		Output  string          `json:"output"`
		Summary string          `json:"summary"`
	}
	_ = json.Unmarshal(message, &msg)

	var chars int
	switch msg.Role {
	case "user":
		chars = estimateContentChars(msg.Content)
		return int(math.Ceil(float64(chars) / 4))
	case "assistant":
		var blocks []struct {
			Type      string         `json:"type"`
			Text      string         `json:"text"`
			Thinking  string         `json:"thinking"`
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(msg.Content, &blocks)
		for _, b := range blocks {
			switch b.Type {
			case "text":
				chars += len(b.Text)
			case "thinking":
				chars += len(b.Thinking)
			case "toolCall":
				chars += len(b.Name) + len(safeJSONStringify(b.Arguments))
			}
		}
		return int(math.Ceil(float64(chars) / 4))
	case "custom", "toolResult":
		chars = estimateContentChars(msg.Content)
		return int(math.Ceil(float64(chars) / 4))
	case "bashExecution":
		chars = len(msg.Command) + len(msg.Output)
		return int(math.Ceil(float64(chars) / 4))
	case "branchSummary", "compactionSummary":
		chars = len(msg.Summary)
		return int(math.Ceil(float64(chars) / 4))
	}
	return 0
}

func estimateContentChars(raw json.RawMessage) int {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return len(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		chars := 0
		for _, b := range blocks {
			if b.Type == "text" {
				chars += len(b.Text)
			} else if b.Type == "image" {
				chars += estimatedImageChars
			}
		}
		return chars
	}
	return 0
}

// CutPointResult is the selected cut point for compaction.
type CutPointResult struct {
	FirstKeptEntryIndex int
	TurnStartIndex      int
	IsSplitTurn         bool
}

func findValidCutPoints(entries []*session.Entry, startIndex, endIndex int) []int {
	var cutPoints []int
	for i := startIndex; i < endIndex; i++ {
		entry := entries[i]
		if entry.Type == "message" {
			var msg struct {
				Role string `json:"role"`
			}
			_ = json.Unmarshal(entry.Message, &msg)
			switch msg.Role {
			case "bashExecution", "custom", "branchSummary", "compactionSummary", "user", "assistant":
				cutPoints = append(cutPoints, i)
			}
		} else if entry.Type == "branch_summary" {
			cutPoints = append(cutPoints, i)
		}
	}
	return cutPoints
}

// FindTurnStartIndex finds the user-visible message that starts the turn.
func FindTurnStartIndex(entries []*session.Entry, entryIndex, startIndex int) int {
	for i := entryIndex; i >= startIndex; i-- {
		entry := entries[i]
		if entry.Type == "branch_summary" {
			return i
		}
		if entry.Type == "message" {
			var msg struct {
				Role string `json:"role"`
			}
			_ = json.Unmarshal(entry.Message, &msg)
			if msg.Role == "user" || msg.Role == "bashExecution" {
				return i
			}
		}
	}
	return -1
}

// FindCutPoint finds the compaction cut point that keeps approximately the
// requested recent-token budget.
func FindCutPoint(entries []*session.Entry, startIndex, endIndex int, keepRecentTokens int) CutPointResult {
	cutPoints := findValidCutPoints(entries, startIndex, endIndex)
	if len(cutPoints) == 0 {
		return CutPointResult{FirstKeptEntryIndex: startIndex, TurnStartIndex: -1, IsSplitTurn: false}
	}
	accumulatedTokens := 0
	cutIndex := cutPoints[0]

	for i := endIndex - 1; i >= startIndex; i-- {
		entry := entries[i]
		if entry.Type != "message" {
			continue
		}
		messageTokens := EstimateTokens(entry.Message)
		accumulatedTokens += messageTokens
		if accumulatedTokens >= keepRecentTokens {
			for c := 0; c < len(cutPoints); c++ {
				if cutPoints[c] >= i {
					cutIndex = cutPoints[c]
					break
				}
			}
			break
		}
	}
	for cutIndex > startIndex {
		prevEntry := entries[cutIndex-1]
		if prevEntry.Type == "compaction" || prevEntry.Type == "message" {
			break
		}
		cutIndex--
	}
	cutEntry := entries[cutIndex]
	isUserMessage := cutEntry.Type == "message"
	if isUserMessage {
		var msg struct {
			Role string `json:"role"`
		}
		_ = json.Unmarshal(cutEntry.Message, &msg)
		isUserMessage = msg.Role == "user"
	}
	turnStartIndex := -1
	if !isUserMessage {
		turnStartIndex = FindTurnStartIndex(entries, cutIndex, startIndex)
	}
	return CutPointResult{
		FirstKeptEntryIndex: cutIndex,
		TurnStartIndex:      turnStartIndex,
		IsSplitTurn:         !isUserMessage && turnStartIndex != -1,
	}
}

// SummarizationSystemPrompt is the system prompt for summarization.
const SummarizationSystemPrompt = `You are a context summarization assistant. Your task is to read a conversation between a user and an AI assistant, then produce a structured summary following the exact format specified.

Do NOT continue the conversation. Do NOT respond to any questions in the conversation. ONLY output the structured summary.`

// CompactionDetails are file-operation details stored on compaction entries.
type CompactionDetails struct {
	ReadFiles     []string `json:"readFiles"`
	ModifiedFiles []string `json:"modifiedFiles"`
}

// CompactResult is generated compaction data ready to be persisted.
type CompactResult struct {
	Summary      string
	TokensBefore int
	Usage        *session.Usage
	RetainedTail []json.RawMessage
	Details      *CompactionDetails
}

// CompactionPreparation is prepared inputs for a compaction run.
type CompactionPreparation struct {
	MessagesToSummarize []json.RawMessage
	TurnPrefixMessages  []json.RawMessage
	RetainedTail        []json.RawMessage
	IsSplitTurn         bool
	TokensBefore        int
	PreviousSummary     string
	FileOps             FileOperations
	Settings            CompactionSettings
}

func getMessageFromEntryForCompaction(entry *session.Entry) json.RawMessage {
	if entry.Type == "compaction" {
		return nil
	}
	if entry.Type == "message" {
		return entry.Message
	}
	if entry.Type == "branch_summary" {
		b, _ := json.Marshal(map[string]any{
			"role": "branchSummary", "summary": entry.Summary, "fromId": entry.FromID, "timestamp": entry.Timestamp,
		})
		return b
	}
	return nil
}

// PrepareCompaction prepares session entries for compaction, or returns nil
// when compaction is not applicable.
func PrepareCompaction(pathEntries []*session.Entry, settings CompactionSettings) (*CompactionPreparation, error) {
	if len(pathEntries) == 0 || pathEntries[len(pathEntries)-1].Type == "compaction" {
		return nil, nil
	}

	prevCompactionIndex := -1
	for i := len(pathEntries) - 1; i >= 0; i-- {
		if pathEntries[i].Type == "compaction" {
			prevCompactionIndex = i
			break
		}
	}

	previousSummary := ""
	compactableEntries := pathEntries
	if prevCompactionIndex >= 0 {
		prevCompaction := pathEntries[prevCompactionIndex]
		previousSummary = prevCompaction.Summary
		var virtualRetained []*session.Entry
		for index, message := range prevCompaction.RetainedTail {
			parentID := prevCompaction.ID
			if index > 0 {
				parentID = prevCompaction.ID + ":retained:" + itoa(index-1)
			}
			virtualRetained = append(virtualRetained, &session.Entry{
				Type: "message", ID: prevCompaction.ID + ":retained:" + itoa(index),
				ParentID: parentID, Seq: prevCompaction.Seq, Timestamp: prevCompaction.Timestamp, Message: message,
			})
		}
		compactableEntries = append(virtualRetained, pathEntries[prevCompactionIndex+1:]...)
	}
	boundaryEnd := len(compactableEntries)

	// Build context messages for token estimation.
	var contextMessages []json.RawMessage
	for _, entry := range pathEntries {
		if entry.Type == "message" {
			contextMessages = append(contextMessages, entry.Message)
		}
	}
	tokensBefore := EstimateContextTokens(contextMessages).Tokens

	cutPoint := FindCutPoint(compactableEntries, 0, boundaryEnd, settings.KeepRecentTokens)
	historyEnd := cutPoint.FirstKeptEntryIndex
	if cutPoint.IsSplitTurn {
		historyEnd = cutPoint.TurnStartIndex
	}
	var messagesToSummarize []json.RawMessage
	for i := 0; i < historyEnd; i++ {
		if msg := getMessageFromEntryForCompaction(compactableEntries[i]); msg != nil {
			messagesToSummarize = append(messagesToSummarize, msg)
		}
	}
	var turnPrefixMessages []json.RawMessage
	if cutPoint.IsSplitTurn {
		for i := cutPoint.TurnStartIndex; i < cutPoint.FirstKeptEntryIndex; i++ {
			if msg := getMessageFromEntryForCompaction(compactableEntries[i]); msg != nil {
				turnPrefixMessages = append(turnPrefixMessages, msg)
			}
		}
	}
	var retainedTail []json.RawMessage
	for i := cutPoint.FirstKeptEntryIndex; i < boundaryEnd; i++ {
		if msg := getMessageFromEntryForCompaction(compactableEntries[i]); msg != nil {
			retainedTail = append(retainedTail, msg)
		}
	}
	fileOps := CreateFileOps()
	for _, msg := range messagesToSummarize {
		ExtractFileOpsFromMessage(msg, &fileOps)
	}
	if cutPoint.IsSplitTurn {
		for _, msg := range turnPrefixMessages {
			ExtractFileOpsFromMessage(msg, &fileOps)
		}
	}

	return &CompactionPreparation{
		MessagesToSummarize: messagesToSummarize,
		TurnPrefixMessages:  turnPrefixMessages,
		RetainedTail:        retainedTail,
		IsSplitTurn:         cutPoint.IsSplitTurn,
		TokensBefore:        tokensBefore,
		PreviousSummary:     previousSummary,
		FileOps:             fileOps,
		Settings:            settings,
	}, nil
}
