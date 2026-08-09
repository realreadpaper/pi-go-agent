package harness

import "encoding/json"

// Compaction summary message constants.
const (
	CompactionSummaryPrefix = `The conversation history before this point was compacted into the following summary:

<summary>
`
	CompactionSummarySuffix = `
</summary>`

	BranchSummaryPrefix = `The following is a summary of a branch that this conversation came back from:

<summary>
`
	BranchSummarySuffix = `</summary>`
)

// BashExecutionMessage is a custom message recording a bash execution.
type BashExecutionMessage struct {
	Role               string `json:"role"`
	Command            string `json:"command"`
	Output             string `json:"output"`
	ExitCode           *int   `json:"exitCode"`
	Cancelled          bool   `json:"cancelled"`
	Truncated          bool   `json:"truncated"`
	FullOutputPath     string `json:"fullOutputPath,omitempty"`
	Timestamp          int64  `json:"timestamp"`
	ExcludeFromContext bool   `json:"excludeFromContext,omitempty"`
}

// CustomMessage is a custom app message.
type CustomMessage struct {
	Role       string          `json:"role"`
	CustomType string          `json:"customType"`
	Content    json.RawMessage `json:"content"`
	Display    bool            `json:"display"`
	Details    any             `json:"details,omitempty"`
	Timestamp  int64           `json:"timestamp"`
}

// BranchSummaryMessage is a message recording a branch summary.
type BranchSummaryMessage struct {
	Role      string `json:"role"`
	Summary   string `json:"summary"`
	FromID    string `json:"fromId"`
	Timestamp int64  `json:"timestamp"`
}

// CompactionSummaryMessage is a message recording a compaction summary.
type CompactionSummaryMessage struct {
	Role         string `json:"role"`
	Summary      string `json:"summary"`
	TokensBefore int    `json:"tokensBefore"`
	Timestamp    int64  `json:"timestamp"`
}

// BashExecutionToText converts a bash execution message to display text.
func BashExecutionToText(msg BashExecutionMessage) string {
	text := "Ran `" + msg.Command + "`\n"
	if msg.Output != "" {
		text += "```\n" + msg.Output + "\n```"
	} else {
		text += "(no output)"
	}
	if msg.Cancelled {
		text += "\n\n(command cancelled)"
	} else if msg.ExitCode != nil && *msg.ExitCode != 0 {
		text += "\n\nCommand exited with code " + itoa(*msg.ExitCode)
	}
	if msg.Truncated && msg.FullOutputPath != "" {
		text += "\n\n[Output truncated. Full output: " + msg.FullOutputPath + "]"
	}
	return text
}

// CreateBranchSummaryMessage creates a branch summary message.
func CreateBranchSummaryMessage(summary, fromID string, timestamp int64) BranchSummaryMessage {
	return BranchSummaryMessage{Role: "branchSummary", Summary: summary, FromID: fromID, Timestamp: timestamp}
}

// CreateCompactionSummaryMessage creates a compaction summary message.
func CreateCompactionSummaryMessage(summary string, tokensBefore, timestamp int64) CompactionSummaryMessage {
	return CompactionSummaryMessage{Role: "compactionSummary", Summary: summary, TokensBefore: int(tokensBefore), Timestamp: timestamp}
}

// CreateCustomMessage creates a custom message.
func CreateCustomMessage(customType string, content json.RawMessage, display bool, details any, timestamp int64) CustomMessage {
	return CustomMessage{Role: "custom", CustomType: customType, Content: content, Display: display, Details: details, Timestamp: timestamp}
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
