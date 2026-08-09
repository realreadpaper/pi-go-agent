package session

import (
	"encoding/json"
	"fmt"
)

// JsonValue is a JSON-serializable value.
type JsonValue = json.RawMessage

// SessionStopReason is the stop reason for a session.
type SessionStopReason string

// IdGenerator generates unique ids.
type IdGenerator interface {
	Next() string
}

// EntryBase is the base of all session entries.
type EntryBase struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	ParentID  string `json:"parentId"`
	Timestamp int64  `json:"timestamp"`
}

// MessageEntry is a message entry.
type MessageEntry struct {
	EntryBase
	Message   json.RawMessage `json:"message"`
	Terminate bool            `json:"terminate,omitempty"`
}

// ModelChangeEntry records a model change.
type ModelChangeEntry struct {
	EntryBase
	Provider string `json:"provider"`
	ModelID  string `json:"modelId"`
}

// ThinkingLevelEntry records a thinking level change.
type ThinkingLevelEntry struct {
	EntryBase
	ThinkingLevel string `json:"thinkingLevel"`
}

// ActiveToolsEntry records an active tools change.
type ActiveToolsEntry struct {
	EntryBase
	ActiveToolNames []string `json:"activeToolNames"`
}

// CompactionEntry records a compaction.
type CompactionEntry struct {
	EntryBase
	Summary      string            `json:"summary"`
	RetainedTail []json.RawMessage `json:"retainedTail"`
	TokensBefore int               `json:"tokensBefore"`
	Details      any               `json:"details,omitempty"`
	Usage        *Usage            `json:"usage,omitempty"`
}

// BranchSummaryEntry records a branch summary.
type BranchSummaryEntry struct {
	EntryBase
	FromID  string `json:"fromId"`
	Summary string `json:"summary"`
	Details any    `json:"details,omitempty"`
	Usage   *Usage `json:"usage,omitempty"`
}

// CustomEntry records a custom entry.
type CustomEntry struct {
	EntryBase
	CustomType string `json:"customType"`
	Data       any    `json:"data,omitempty"`
}

// Entry is a union of all entry types.
type Entry struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	ParentID  string `json:"parentId"`
	Timestamp int64  `json:"timestamp"`

	// Message
	Message   json.RawMessage `json:"message,omitempty"`
	Terminate bool            `json:"terminate,omitempty"`

	// ModelChange
	Provider string `json:"provider,omitempty"`
	ModelID  string `json:"modelId,omitempty"`

	// ThinkingLevel
	ThinkingLevel string `json:"thinkingLevel,omitempty"`

	// ActiveTools
	ActiveToolNames []string `json:"activeToolNames,omitempty"`

	// Compaction
	Summary      string            `json:"summary,omitempty"`
	RetainedTail []json.RawMessage `json:"retainedTail,omitempty"`
	TokensBefore int               `json:"tokensBefore,omitempty"`

	// BranchSummary
	FromID string `json:"fromId,omitempty"`

	// Custom
	CustomType string `json:"customType,omitempty"`
	Data       any    `json:"data,omitempty"`

	// Usage
	Usage *Usage `json:"usage,omitempty"`
}

// Usage is token usage.
type Usage struct {
	Input       int  `json:"input"`
	Output      int  `json:"output"`
	CacheRead   int  `json:"cacheRead"`
	CacheWrite  int  `json:"cacheWrite"`
	TotalTokens int  `json:"totalTokens"`
	Cost        Cost `json:"cost"`
}

// Cost is a cost breakdown.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// ProvisionedEntry is an entry without storage-assigned fields.
type ProvisionedEntry struct {
	Type            string            `json:"type"`
	ID              string            `json:"id"`
	Message         json.RawMessage   `json:"message,omitempty"`
	Terminate       bool              `json:"terminate,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	ThinkingLevel   string            `json:"thinkingLevel,omitempty"`
	ActiveToolNames []string          `json:"activeToolNames,omitempty"`
	Summary         string            `json:"summary,omitempty"`
	RetainedTail    []json.RawMessage `json:"retainedTail,omitempty"`
	TokensBefore    int               `json:"tokensBefore,omitempty"`
	FromID          string            `json:"fromId,omitempty"`
	CustomType      string            `json:"customType,omitempty"`
	Data            any               `json:"data,omitempty"`
	Usage           *Usage            `json:"usage,omitempty"`
}

// RecordBase is the base of all lane records.
type RecordBase struct {
	ID        string `json:"id"`
	Seq       int    `json:"seq"`
	Lane      string `json:"lane"`
	Timestamp int64  `json:"timestamp"`
}

// OperationStartedRecord records the start of an operation.
type OperationStartedRecord struct {
	RecordBase
	Type         string `json:"type"`
	SourceLeafID string `json:"sourceLeafId"`
	Intent       Intent `json:"intent"`
}

// Intent is the intent of an operation.
type Intent struct {
	Kind string `json:"kind"`
	// run
	OriginalPrompt       []json.RawMessage    `json:"originalPrompt,omitempty"`
	InitialMessages      []ProvisionedEntry   `json:"initialMessages,omitempty"`
	SystemPromptOverride string               `json:"systemPromptOverride,omitempty"`
	ResumeData           map[string]JsonValue `json:"resumeData,omitempty"`
	// compaction
	CustomInstructions string `json:"customInstructions,omitempty"`
	ResultEntryID      string `json:"resultEntryId,omitempty"`
	// navigation
	TargetID       string `json:"targetId,omitempty"`
	Summarize      bool   `json:"summarize,omitempty"`
	Label          string `json:"label,omitempty"`
	SummaryEntryID string `json:"summaryEntryId,omitempty"`
}

// AbortRequestedRecord records an abort request.
type AbortRequestedRecord struct {
	RecordBase
	Type  string `json:"type"`
	RunID string `json:"runId"`
}

// OperationFinishedRecord records the finish of an operation.
type OperationFinishedRecord struct {
	RecordBase
	Type    string          `json:"type"`
	RunID   string          `json:"runId"`
	Outcome string          `json:"outcome"`
	Error   *OperationError `json:"error,omitempty"`
}

// OperationError is an operation error.
type OperationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// StepAttemptRecord records a step attempt.
type StepAttemptRecord struct {
	RecordBase
	Type             string `json:"type"`
	RunID            string `json:"runId"`
	Step             string `json:"step"`
	Attempt          int    `json:"attempt"`
	ResultEntryID    string `json:"resultEntryId"`
	CompactionReason string `json:"compactionReason,omitempty"`
}

// ToolStartedRecord records a tool start.
type ToolStartedRecord struct {
	RecordBase
	Type             string         `json:"type"`
	RunID            string         `json:"runId"`
	AssistantEntryID string         `json:"assistantEntryId"`
	ToolIndex        int            `json:"toolIndex"`
	ToolCallID       string         `json:"toolCallId"`
	ToolName         string         `json:"toolName"`
	EffectiveArgs    map[string]any `json:"effectiveArgs"`
	ResultEntryID    string         `json:"resultEntryId"`
	Replay           string         `json:"replay"`
}

// QueueEnqueuedRecord records a queue enqueue.
type QueueEnqueuedRecord struct {
	RecordBase
	Type   string           `json:"type"`
	Queue  string           `json:"queue"`
	RunID  string           `json:"runId,omitempty"`
	Target ProvisionedEntry `json:"target"`
}

// QueueCancelledRecord records a queue cancel.
type QueueCancelledRecord struct {
	RecordBase
	Type    string `json:"type"`
	RunID   string `json:"runId,omitempty"`
	EntryID string `json:"entryId"`
}

// WriteDeferredRecord records a deferred write.
type WriteDeferredRecord struct {
	RecordBase
	Type   string           `json:"type"`
	RunID  string           `json:"runId"`
	Target ProvisionedEntry `json:"target"`
}

// UsageRecord records usage.
type UsageRecord struct {
	RecordBase
	Type       string `json:"type"`
	Usage      Usage  `json:"usage"`
	Cause      string `json:"cause"`
	RunID      string `json:"runId,omitempty"`
	EntryID    string `json:"entryId,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`
	Details    any    `json:"details,omitempty"`
}

// LaneRecord is a union of all record types.
type LaneRecord struct {
	RecordBase
	Type string `json:"type"`

	// operation_started
	SourceLeafID string `json:"sourceLeafId,omitempty"`
	Intent       Intent `json:"intent,omitempty"`

	// abort_requested / operation_finished
	RunID   string          `json:"runId,omitempty"`
	Outcome string          `json:"outcome,omitempty"`
	Error   *OperationError `json:"error,omitempty"`

	// step_attempt
	Step             string `json:"step,omitempty"`
	Attempt          int    `json:"attempt,omitempty"`
	ResultEntryID    string `json:"resultEntryId,omitempty"`
	CompactionReason string `json:"compactionReason,omitempty"`

	// tool_started
	AssistantEntryID string         `json:"assistantEntryId,omitempty"`
	ToolIndex        int            `json:"toolIndex,omitempty"`
	ToolCallID       string         `json:"toolCallId,omitempty"`
	ToolName         string         `json:"toolName,omitempty"`
	EffectiveArgs    map[string]any `json:"effectiveArgs,omitempty"`
	Replay           string         `json:"replay,omitempty"`

	// queue_enqueued / write_deferred
	Queue  string           `json:"queue,omitempty"`
	Target ProvisionedEntry `json:"target,omitempty"`

	// queue_cancelled
	EntryID string `json:"entryId,omitempty"`

	// usage
	Usage      Usage  `json:"usage,omitempty"`
	Cause      string `json:"cause,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	Details    any    `json:"details,omitempty"`
}

// NewRecord is a record without storage-assigned fields.
type NewRecord struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Lane string `json:"lane"`

	SourceLeafID     string           `json:"sourceLeafId,omitempty"`
	Intent           Intent           `json:"intent,omitempty"`
	RunID            string           `json:"runId,omitempty"`
	Outcome          string           `json:"outcome,omitempty"`
	Error            *OperationError  `json:"error,omitempty"`
	Step             string           `json:"step,omitempty"`
	Attempt          int              `json:"attempt,omitempty"`
	ResultEntryID    string           `json:"resultEntryId,omitempty"`
	CompactionReason string           `json:"compactionReason,omitempty"`
	AssistantEntryID string           `json:"assistantEntryId,omitempty"`
	ToolIndex        int              `json:"toolIndex,omitempty"`
	ToolCallID       string           `json:"toolCallId,omitempty"`
	ToolName         string           `json:"toolName,omitempty"`
	EffectiveArgs    map[string]any   `json:"effectiveArgs,omitempty"`
	Replay           string           `json:"replay,omitempty"`
	Queue            string           `json:"queue,omitempty"`
	Target           ProvisionedEntry `json:"target,omitempty"`
	EntryID          string           `json:"entryId,omitempty"`
	Usage            Usage            `json:"usage,omitempty"`
	Cause            string           `json:"cause,omitempty"`
	StopReason       string           `json:"stopReason,omitempty"`
	Details          any              `json:"details,omitempty"`
}

// EntryOrder is the order of entries.
type EntryOrder string

const (
	EntryOrderNewestFirst EntryOrder = "newestFirst"
	EntryOrderOldestFirst EntryOrder = "oldestFirst"
)

// EntryCursor is a cursor for entry queries.
type EntryCursor struct {
	AfterSeq int `json:"afterSeq"`
}

// EntryQuery is a query for entries.
type EntryQuery struct {
	Type       string       `json:"type,omitempty"`
	CustomType string       `json:"customType,omitempty"`
	Order      EntryOrder   `json:"order,omitempty"`
	Limit      int          `json:"limit,omitempty"`
	Cursor     *EntryCursor `json:"cursor,omitempty"`
}

// BranchBounds bounds a branch scan.
type BranchBounds struct {
	Start      string `json:"start,omitempty"`
	StopAtType string `json:"stopAtType,omitempty"`
	StopAtID   string `json:"stopAtId,omitempty"`
}

// RecordQuery is a query for records.
type RecordQuery struct {
	Lane          string     `json:"lane,omitempty"`
	Type          string     `json:"type,omitempty"`
	RunID         string     `json:"runId,omitempty"`
	OperationKind string     `json:"operationKind,omitempty"`
	AfterSeq      int        `json:"afterSeq,omitempty"`
	Order         EntryOrder `json:"order,omitempty"`
	Limit         int        `json:"limit,omitempty"`
}

// SessionMetadata is session metadata.
type SessionMetadata struct {
	ID              string `json:"id"`
	CreatedAt       int64  `json:"createdAt"`
	ParentSessionID string `json:"parentSessionId,omitempty"`
}

// SessionStats is session statistics.
type SessionStats struct {
	MessageCount   int     `json:"messageCount"`
	CachedTokens   int     `json:"cachedTokens"`
	UncachedTokens int     `json:"uncachedTokens"`
	TotalTokens    int     `json:"totalTokens"`
	CostTotal      float64 `json:"costTotal"`
}

// LanePointer points to a lane's leaf.
type LanePointer struct {
	Lane   string `json:"lane"`
	LeafID string `json:"leafId"`
}

// LogItem is a log item.
type LogItem struct {
	Kind string `json:"kind"`
	Seq  int    `json:"seq"`

	// entry
	Entry *Entry `json:"entry,omitempty"`
	// record
	Record *LaneRecord `json:"record,omitempty"`
	// lane
	Lane   string `json:"lane,omitempty"`
	LeafID string `json:"leafId,omitempty"`
	// fact
	Fact     string `json:"fact,omitempty"`
	Name     string `json:"name,omitempty"`
	TargetID string `json:"targetId,omitempty"`
	Label    string `json:"label,omitempty"`
}

// LogOptions are options for getLog.
type LogOptions struct {
	AfterSeq int `json:"afterSeq,omitempty"`
	Limit    int `json:"limit,omitempty"`
}

// SessionErrorCode is a session error code.
type SessionErrorCode string

const (
	SessionErrorNotFound          SessionErrorCode = "not_found"
	SessionErrorAlreadyExists     SessionErrorCode = "already_exists"
	SessionErrorInvalidEntry      SessionErrorCode = "invalid_entry"
	SessionErrorInvalidPayload    SessionErrorCode = "invalid_payload"
	SessionErrorInvalidLane       SessionErrorCode = "invalid_lane"
	SessionErrorInvalidQuery      SessionErrorCode = "invalid_query"
	SessionErrorInvalidForkTarget SessionErrorCode = "invalid_fork_target"
	SessionErrorStorage           SessionErrorCode = "storage"
)

// SessionError is a session error.
type SessionError struct {
	Code    SessionErrorCode
	Message string
	Cause   error
}

func (e *SessionError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *SessionError) Unwrap() error { return e.Cause }

// NewSessionError creates a SessionError.
func NewSessionError(code SessionErrorCode, message string, cause error) *SessionError {
	return &SessionError{Code: code, Message: message, Cause: cause}
}
