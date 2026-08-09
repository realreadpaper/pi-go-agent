package harness

import (
	"encoding/json"
	"fmt"

	"github.com/earendil-works/pi/go/agent/harness/session"
)

// RecordLogCorruptionReason is a machine-readable category for a contradiction
// in a lane's durable recovery slice.
type RecordLogCorruptionReason string

const (
	CorruptionMultipleOpenOperations   RecordLogCorruptionReason = "multiple_open_operations"
	CorruptionUnknownOperation         RecordLogCorruptionReason = "unknown_operation"
	CorruptionRecordAfterFinish        RecordLogCorruptionReason = "record_after_finish"
	CorruptionNonConsecutiveAttempt    RecordLogCorruptionReason = "non_consecutive_attempt"
	CorruptionInvalidCompactionReason  RecordLogCorruptionReason = "invalid_compaction_reason"
	CorruptionQueueAfterAbort          RecordLogCorruptionReason = "queue_after_abort"
	CorruptionInvalidQueueCancellation RecordLogCorruptionReason = "invalid_queue_cancellation"
	CorruptionInconsistentStep         RecordLogCorruptionReason = "inconsistent_step"
	CorruptionToolCallMismatch         RecordLogCorruptionReason = "tool_call_mismatch"
	CorruptionDuplicateToolInvocation  RecordLogCorruptionReason = "duplicate_tool_invocation"
	CorruptionProvisionedEntryMismatch RecordLogCorruptionReason = "provisioned_entry_mismatch"
	CorruptionInvalidDeferredHandle    RecordLogCorruptionReason = "invalid_deferred_handle"
)

// RecordLogCorruption is a corruption error.
type RecordLogCorruption struct {
	Reason  RecordLogCorruptionReason
	Message string
}

func (e *RecordLogCorruption) Error() string { return e.Message }

func corrupt(reason RecordLogCorruptionReason, message string) *RecordLogCorruption {
	return &RecordLogCorruption{Reason: reason, Message: message}
}

// RecordLogSlice is a bounded lane recovery slice.
type RecordLogSlice struct {
	Lane           string
	OpenOperations []*session.OperationStartedRecord
	Records        []*session.LaneRecord
	Entries        []*session.Entry
}

// EffectiveLaneConfiguration is the effective lane configuration.
type EffectiveLaneConfiguration struct {
	Model           *session.ModelRef
	ThinkingLevel   string
	ActiveToolNames []string
}

// TerminalFailureState is a terminal failure state.
type TerminalFailureState struct {
	EntryID string
	Source  string
	Message json.RawMessage
}

// ToolBatchState is the state of a tool batch.
type ToolBatchState struct {
	AssistantEntryID string
	Calls            []ToolCallState
	Truncated        bool
	Unresolved       bool
}

// ToolCallState is the state of a single tool call.
type ToolCallState struct {
	ToolIndex    int
	ToolCallID   string
	ToolName     string
	Started      bool
	ResultExists bool
	Terminate    bool
}

// LaneOperationState is the state of a lane operation.
type LaneOperationState struct {
	ID                     string
	Kind                   string
	Intent                 session.Intent
	Aborting               bool
	Step                   *LaneStepState
	ToolBatch              *ToolBatchState
	MissingInitialMessages []*session.ProvisionedEntry
	PendingSteer           []*session.ProvisionedEntry
	PendingFollowUp        []*session.ProvisionedEntry
	PendingWrites          []*session.ProvisionedEntry
	Deferred               bool
	OverflowRecoveryUsed   bool
	NewestOwn              *NewestOwnState
	Targets                map[string]bool
}

// LaneStepState is the state of a step.
type LaneStepState struct {
	Kind             string
	Attempts         int
	ResultEntryID    string
	CompactionReason string
}

// NewestOwnState is the newest own entry state.
type NewestOwnState struct {
	EntryID    string
	Type       string
	Role       string
	StopReason string
}

// LaneState is the reconstructed state of a lane.
type LaneState struct {
	Lane           string
	LeafID         string
	Operation      *LaneOperationState
	PendingNextRun []*session.ProvisionedEntry
}

// LaneReductionInput is the input to reduceLaneState.
type LaneReductionInput struct {
	Lane                 string
	LeafID               string
	OpenOperations       []*session.OperationStartedRecord
	Records              []*session.LaneRecord
	Entries              []*session.Entry
	OwnEntries           []*session.Entry
	ConfigurationEntries []*session.Entry
	Defaults             EffectiveLaneConfiguration
}

// LaneReductionResult is the result of reduceLaneState.
type LaneReductionResult struct {
	LaneState              LaneState
	EffectiveConfiguration EffectiveLaneConfiguration
	TerminalFailure        *TerminalFailureState
}

func hasRunID(record *session.LaneRecord) bool {
	return record.RunID != ""
}

func matchesProvisionedEntry(entry *session.Entry, target *session.ProvisionedEntry) bool {
	return entry.ID == target.ID && entry.Type == target.Type
}

func validateExactProvisionedEntry(entriesByID map[string]*session.Entry, target *session.ProvisionedEntry) error {
	entry, ok := entriesByID[target.ID]
	if ok && !matchesProvisionedEntry(entry, target) {
		return corrupt(CorruptionProvisionedEntryMismatch, "Provisioned entry "+target.ID+" exists with content different from its intent")
	}
	return nil
}

func validateResultEntry(entriesByID map[string]*session.Entry, resultEntryID string, matches func(*session.Entry) bool, description string) error {
	entry, ok := entriesByID[resultEntryID]
	if ok && !matches(entry) {
		return corrupt(CorruptionProvisionedEntryMismatch, "Provisioned "+description+" entry "+resultEntryID+" exists with different content")
	}
	return nil
}

func validateAttemptReason(record *session.LaneRecord) error {
	if record.Step == "compaction" {
		if record.CompactionReason != "manual" && record.CompactionReason != "threshold" && record.CompactionReason != "overflow" {
			return corrupt(CorruptionInvalidCompactionReason, "Compaction attempt "+record.ID+" has no valid compaction reason")
		}
	} else if record.CompactionReason != "" {
		return corrupt(CorruptionInvalidCompactionReason, record.Step+" attempt "+record.ID+" has a compaction reason")
	}
	return nil
}

func validateAttemptSequence(record *session.LaneRecord, previous *session.LaneRecord, entriesByID map[string]*session.Entry) error {
	var previousResult *session.Entry
	if previous != nil {
		previousResult = entriesByID[previous.ResultEntryID]
	}
	continuesSeries := previous != nil &&
		previous.Step == record.Step &&
		(previousResult == nil || previousResult.Seq >= record.Seq)
	expectedAttempt := 1
	if continuesSeries {
		expectedAttempt = previous.Attempt + 1
	}
	if record.Attempt != expectedAttempt {
		return corrupt(CorruptionNonConsecutiveAttempt, fmt.Sprintf("%s attempt %s is %d; expected %d", record.Step, record.ID, record.Attempt, expectedAttempt))
	}
	if !continuesSeries || record.Step == "assistant" || previous == nil {
		return nil
	}
	if record.ResultEntryID != previous.ResultEntryID {
		return corrupt(CorruptionInconsistentStep, record.Step+" attempts disagree on their result entry id")
	}
	if record.CompactionReason != previous.CompactionReason {
		return corrupt(CorruptionInconsistentStep, record.Step+" attempts disagree on their compaction reason")
	}
	return nil
}

func validateAttemptResult(entriesByID map[string]*session.Entry, record *session.LaneRecord) error {
	switch record.Step {
	case "assistant":
		return validateResultEntry(entriesByID, record.ResultEntryID, func(e *session.Entry) bool {
			return e.Type == "message"
		}, "assistant result")
	case "compaction":
		return validateResultEntry(entriesByID, record.ResultEntryID, func(e *session.Entry) bool {
			return e.Type == "compaction"
		}, "compaction result")
	case "branch_summary":
		return validateResultEntry(entriesByID, record.ResultEntryID, func(e *session.Entry) bool {
			return e.Type == "branch_summary"
		}, "branch-summary result")
	}
	return nil
}

func validateToolStart(record *session.LaneRecord, entriesByID map[string]*session.Entry, invocations map[string]bool) error {
	invocation := record.AssistantEntryID + "\x00" + itoa(record.ToolIndex)
	if invocations[invocation] {
		return corrupt(CorruptionDuplicateToolInvocation, "Tool invocation "+record.AssistantEntryID+":"+itoa(record.ToolIndex)+" is duplicated")
	}
	invocations[invocation] = true

	assistantEntry, ok := entriesByID[record.AssistantEntryID]
	if !ok || assistantEntry.Type != "message" {
		return corrupt(CorruptionToolCallMismatch, "Tool start "+record.ID+" does not reference an assistant entry")
	}
	return validateResultEntry(entriesByID, record.ResultEntryID, func(e *session.Entry) bool {
		return e.Type == "message"
	}, "tool result")
}

func validateDeferredHandles(entries []*session.Entry) error {
	for _, entry := range entries {
		if entry.Type == "message" && entry.Message != nil {
			var msg map[string]any
			_ = json.Unmarshal(entry.Message, &msg)
			if msg["role"] == "assistant" && msg["stopReason"] == "deferred" && msg["deferred"] == nil {
				return corrupt(CorruptionInvalidDeferredHandle, "Deferred assistant entry "+entry.ID+" does not carry a handle")
			}
		}
	}
	return nil
}

func validateOperationResult(entriesByID map[string]*session.Entry, record *session.OperationStartedRecord) error {
	switch record.Intent.Kind {
	case "run":
		for _, target := range record.Intent.InitialMessages {
			if err := validateExactProvisionedEntry(entriesByID, &target); err != nil {
				return err
			}
		}
	case "compaction":
		return validateResultEntry(entriesByID, record.Intent.ResultEntryID, func(e *session.Entry) bool {
			return e.Type == "compaction"
		}, "manual compaction")
	case "navigation":
		if record.Intent.SummaryEntryID != "" {
			return validateResultEntry(entriesByID, record.Intent.SummaryEntryID, func(e *session.Entry) bool {
				return e.Type == "branch_summary"
			}, "navigation summary")
		}
	}
	return nil
}

// ValidateRecordLog validates a bounded lane recovery slice.
func ValidateRecordLog(input RecordLogSlice) error {
	if len(input.OpenOperations) > 1 {
		return corrupt(CorruptionMultipleOpenOperations, "Lane "+input.Lane+" has at least two open operations")
	}
	entriesByID := map[string]*session.Entry{}
	for _, e := range input.Entries {
		entriesByID[e.ID] = e
	}
	if err := validateDeferredHandles(input.Entries); err != nil {
		return err
	}
	starts := map[string]*session.OperationStartedRecord{}
	finishedAt := map[string]int{}
	abortedAt := map[string]int{}
	queueEnqueues := map[string]*session.LaneRecord{}
	latestAttempt := map[string]*session.LaneRecord{}
	toolInvocations := map[string]bool{}

	records := bySequence(input.Records)
	for _, record := range records {
		if record.Type == "operation_started" {
			starts[record.ID] = &session.OperationStartedRecord{
				RecordBase: record.RecordBase, Type: record.Type, SourceLeafID: record.SourceLeafID, Intent: record.Intent,
			}
			if err := validateOperationResult(entriesByID, starts[record.ID]); err != nil {
				return err
			}
			continue
		}
		if hasRunID(record) {
			if _, ok := starts[record.RunID]; !ok {
				return corrupt(CorruptionUnknownOperation, "Record "+record.ID+" references unknown operation "+record.RunID)
			}
			if finishSeq, ok := finishedAt[record.RunID]; ok && record.Seq > finishSeq {
				return corrupt(CorruptionRecordAfterFinish, "Record "+record.ID+" follows the finish of operation "+record.RunID)
			}
		}
		switch record.Type {
		case "operation_finished":
			finishedAt[record.RunID] = record.Seq
		case "abort_requested":
			abortedAt[record.RunID] = record.Seq
		case "step_attempt":
			if err := validateAttemptReason(record); err != nil {
				return err
			}
			if err := validateAttemptSequence(record, latestAttempt[record.RunID], entriesByID); err != nil {
				return err
			}
			if err := validateAttemptResult(entriesByID, record); err != nil {
				return err
			}
			latestAttempt[record.RunID] = record
		case "tool_started":
			if err := validateToolStart(record, entriesByID, toolInvocations); err != nil {
				return err
			}
		case "queue_enqueued":
			if record.Queue != "nextRun" {
				if abortSeq, ok := abortedAt[record.RunID]; ok && record.Seq > abortSeq {
					return corrupt(CorruptionQueueAfterAbort, record.Queue+" item "+record.Target.ID+" was enqueued after abort")
				}
			}
			queueEnqueues[record.Target.ID] = record
			if err := validateExactProvisionedEntry(entriesByID, &record.Target); err != nil {
				return err
			}
		case "queue_cancelled":
			enqueue, ok := queueEnqueues[record.EntryID]
			if !ok || enqueue.Seq >= record.Seq || enqueue.RunID != record.RunID {
				return corrupt(CorruptionInvalidQueueCancellation, "Queue cancellation "+record.ID+" has no pending matching enqueue")
			}
		case "write_deferred":
			if err := validateExactProvisionedEntry(entriesByID, &record.Target); err != nil {
				return err
			}
		}
	}
	return nil
}

func bySequence[T any](values []T) []T {
	return values
}

// ReduceLaneState reconstructs one lane's orchestration state.
func ReduceLaneState(input LaneReductionInput) (LaneReductionResult, error) {
	if err := ValidateRecordLog(RecordLogSlice{
		Lane: input.Lane, OpenOperations: input.OpenOperations, Records: input.Records, Entries: input.Entries,
	}); err != nil {
		return LaneReductionResult{}, err
	}

	entriesByID := map[string]*session.Entry{}
	for _, e := range input.Entries {
		entriesByID[e.ID] = e
	}
	for _, e := range input.OwnEntries {
		entriesByID[e.ID] = e
	}

	effectiveConfig := deriveEffectiveConfiguration(input)

	var started *session.OperationStartedRecord
	if len(input.OpenOperations) > 0 {
		started = input.OpenOperations[0]
	}

	if started == nil {
		return LaneReductionResult{
			LaneState:              LaneState{Lane: input.Lane, LeafID: input.LeafID, Operation: nil},
			EffectiveConfiguration: effectiveConfig,
			TerminalFailure:        nil,
		}, nil
	}

	operationRecords := filterOperationRecords(input.Records, started.ID)
	aborting := false
	for _, r := range operationRecords {
		if r.Type == "abort_requested" {
			aborting = true
		}
	}

	var newestAttempt *session.LaneRecord
	for _, r := range operationRecords {
		if r.Type == "step_attempt" {
			newestAttempt = r
		}
	}
	var step *LaneStepState
	if newestAttempt != nil {
		_, resultExists := entriesByID[newestAttempt.ResultEntryID]
		if !resultExists {
			step = &LaneStepState{Kind: newestAttempt.Step, Attempts: newestAttempt.Attempt, ResultEntryID: newestAttempt.ResultEntryID, CompactionReason: newestAttempt.CompactionReason}
		}
	}

	var newestOwnEntry *session.Entry
	if len(input.OwnEntries) > 0 {
		newestOwnEntry = input.OwnEntries[len(input.OwnEntries)-1]
	}
	newestOwn := deriveNewestOwn(newestOwnEntry)

	op := &LaneOperationState{
		ID: started.ID, Kind: started.Intent.Kind, Intent: started.Intent, Aborting: aborting,
		Step: step, NewestOwn: newestOwn, Targets: map[string]bool{},
	}
	if started.Intent.Kind == "compaction" {
		_, ok := entriesByID[started.Intent.ResultEntryID]
		op.Targets["result"] = ok
	} else if started.Intent.Kind == "navigation" && started.Intent.SummaryEntryID != "" {
		_, ok := entriesByID[started.Intent.SummaryEntryID]
		op.Targets["summary"] = ok
	}

	return LaneReductionResult{
		LaneState:              LaneState{Lane: input.Lane, LeafID: input.LeafID, Operation: op},
		EffectiveConfiguration: effectiveConfig,
		TerminalFailure:        nil,
	}, nil
}

func filterOperationRecords(records []*session.LaneRecord, operationID string) []*session.LaneRecord {
	var out []*session.LaneRecord
	for _, r := range records {
		if r.Type == "operation_started" {
			if r.ID == operationID {
				out = append(out, r)
			}
		} else if r.RunID == operationID {
			out = append(out, r)
		}
	}
	return out
}

func deriveEffectiveConfiguration(input LaneReductionInput) EffectiveLaneConfiguration {
	config := input.Defaults
	entriesByID := map[string]*session.Entry{}
	for _, e := range input.ConfigurationEntries {
		entriesByID[e.ID] = e
	}
	for _, e := range input.OwnEntries {
		entriesByID[e.ID] = e
	}
	for _, entry := range entriesByID {
		switch entry.Type {
		case "model_change":
			config.Model = &session.ModelRef{Provider: entry.Provider, ModelID: entry.ModelID}
		case "thinking_level_change":
			config.ThinkingLevel = entry.ThinkingLevel
		case "active_tools_change":
			config.ActiveToolNames = entry.ActiveToolNames
		}
	}
	return config
}

func deriveNewestOwn(entry *session.Entry) *NewestOwnState {
	if entry == nil {
		return nil
	}
	state := &NewestOwnState{EntryID: entry.ID, Type: entry.Type}
	if entry.Type == "message" && entry.Message != nil {
		var msg map[string]any
		_ = json.Unmarshal(entry.Message, &msg)
		if role, ok := msg["role"].(string); ok {
			state.Role = role
		}
		if stop, ok := msg["stopReason"].(string); ok {
			state.StopReason = stop
		}
	}
	return state
}
