package harness

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/earendil-works/pi/go/agent"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

// LaneBusy is returned when a lane is busy.
type LaneBusy struct {
	Lane          string
	OperationID   string
	OperationKind string
	Message       string
}

func (e *LaneBusy) Error() string { return e.Message }

// MissingIdentities is returned when tools/models are missing.
type MissingIdentities struct {
	Lane    string
	Tools   []string
	Models  []string
	Message string
}

func (e *MissingIdentities) Error() string { return e.Message }

// NoActiveRun is returned when there is no active run.
type NoActiveRun struct {
	Lane    string
	Message string
}

func (e *NoActiveRun) Error() string { return e.Message }

// NoActiveOperation is returned when there is no active operation.
type NoActiveOperation struct {
	Lane    string
	Message string
}

func (e *NoActiveOperation) Error() string { return e.Message }

// NothingToResume is returned when there is nothing to resume.
type NothingToResume struct {
	Lane    string
	Message string
}

func (e *NothingToResume) Error() string { return e.Message }

// InvalidMessage is returned for an invalid message.
type InvalidMessage struct {
	Lane    string
	Reason  string
	Message string
}

func (e *InvalidMessage) Error() string { return e.Message }

// UnknownSkill is returned for an unknown skill.
type UnknownSkill struct {
	Name    string
	Message string
}

func (e *UnknownSkill) Error() string { return e.Message }

// UnknownTemplate is returned for an unknown template.
type UnknownTemplate struct {
	Name    string
	Message string
}

func (e *UnknownTemplate) Error() string { return e.Message }

// UnknownTarget is returned for an unknown target.
type UnknownTarget struct {
	TargetID string
	Message  string
}

func (e *UnknownTarget) Error() string { return e.Message }

// UnknownQueueItem is returned for an unknown queue item.
type UnknownQueueItem struct {
	Lane    string
	EntryID string
	Message string
}

func (e *UnknownQueueItem) Error() string { return e.Message }

// LaneExists is returned when a lane already exists.
type LaneExists struct {
	Lane    string
	Message string
}

func (e *LaneExists) Error() string { return e.Message }

// InvalidLane is returned for an invalid lane.
type InvalidLane struct {
	Lane    string
	Reason  string
	Message string
}

func (e *InvalidLane) Error() string { return e.Message }

// NothingToCompact is returned when there is nothing to compact.
type NothingToCompact struct {
	Lane    string
	Message string
}

func (e *NothingToCompact) Error() string { return e.Message }

// Closed is returned when the harness is closed.
type Closed struct {
	Message string
}

func (e *Closed) Error() string { return e.Message }

// OperationError is an operation error.
type OperationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RunOutcome is the outcome of a run.
type RunOutcome struct {
	Kind         string
	LeafID       string
	FinalEntryID string
	FinalMessage json.RawMessage
	Error        *OperationError
	Deferred     *DeferredHandle
}

// DeferredHandle is a deferred handle.
type DeferredHandle struct {
	Provider    string `json:"provider"`
	ModelID     string `json:"modelId"`
	API         string `json:"api"`
	ID          string `json:"id"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
	PollAfterMs int64  `json:"pollAfterMs,omitempty"`
	Data        any    `json:"data,omitempty"`
}

// RunResult is the result of a run.
type RunResult struct {
	RunID string
	RunOutcome
}

// CompactionOutcome is the outcome of a compaction.
type CompactionOutcome struct {
	Kind   string
	LeafID string
	Entry  *session.CompactionEntry
	Error  *OperationError
}

// CompactionResult is the result of a compaction.
type CompactionResult struct {
	RunID string
	CompactionOutcome
}

// NavigationOutcome is the outcome of a navigation.
type NavigationOutcome struct {
	Kind         string
	NewLeafID    string
	SummaryEntry *session.BranchSummaryEntry
	LeafID       string
	Error        *OperationError
}

// NavigationResult is the result of a navigation.
type NavigationResult struct {
	RunID string
	NavigationOutcome
}

// QueueResult is the result of a queue operation.
type QueueResult struct {
	EntryID string
}

// CancelQueuedResult is the result of cancelling a queued item.
type CancelQueuedResult struct {
	Outcome string
}

// AbortResult is the result of an abort.
type AbortResult struct {
	RunID    string
	Steer    []json.RawMessage
	FollowUp []json.RawMessage
}

// ResumeOutcome is the outcome of a resume.
type ResumeOutcome struct {
	Operation string
	RunID     string
	RunOutcome
}

// ResumeResult is the result of a resume.
type ResumeResult struct {
	ResumeOutcome
}

// CreateLaneResult is the result of creating a lane.
type CreateLaneResult struct {
	Lane *AgentLane
}

// NavigateOptions are options for navigation.
type NavigateOptions struct {
	Summarize          bool
	CustomInstructions string
	Label              string
}

// SuspendedOperation describes a suspended operation.
type SuspendedOperation struct {
	Lane      string
	Kind      string
	ID        string
	StartedAt int64
	Reason    string
	Prompt    []json.RawMessage
	Deferred  *DeferredHandle
	Aborting  *AbortState
	Missing   MissingState
}

// AbortState is the abort state.
type AbortState struct {
	Steer    []json.RawMessage
	FollowUp []json.RawMessage
}

// MissingState is the missing state.
type MissingState struct {
	Tools  []string
	Models []string
}

// LaneInfo describes a lane.
type LaneInfo struct {
	Name      string
	LeafID    string
	Operation *LaneOperationInfo
}

// LaneOperationInfo describes a lane operation.
type LaneOperationInfo struct {
	ID     string
	Kind   string
	Status string
}

// QueuedItem is a queued item.
type QueuedItem struct {
	EntryID string
	Message json.RawMessage
}

// LaneSnapshot is a snapshot of a lane.
type LaneSnapshot struct {
	Lane          string
	Transcript    []*session.Entry
	LeafID        string
	Operation     *LaneOperationInfo
	Queues        LaneQueues
	PendingWrites []PendingWrite
	Faulted       bool
}

// LaneQueues are the queues of a lane.
type LaneQueues struct {
	Steer    []QueuedItem
	FollowUp []QueuedItem
	NextRun  []QueuedItem
}

// PendingWrite is a pending write.
type PendingWrite struct {
	ID    string
	Entry *session.ProvisionedEntry
}

// SessionSnapshot is a snapshot of a session.
type SessionSnapshot struct {
	Lanes   []LaneInfo
	Faulted bool
}

// ActionInfo describes an action.
type ActionInfo struct {
	Kind       string
	EntryType  string
	EntryID    string
	RecordType string
	To         string
	Fact       string
	Outcome    string
	Queue      string
	Step       string
	Attempt    int
	ToolCallID string
	ToolName   string
	Provider   string
	ID         string
	HookName   string
	DelayMs    int
}

// HookName is a hook name.
type HookName string

// Hook names.
const (
	HookBeforeRun        HookName = "before_run"
	HookBeforeResume     HookName = "before_resume"
	HookBeforeRunEnd     HookName = "before_run_end"
	HookTransformContext HookName = "transform_context"
	HookBeforeRequest    HookName = "before_request"
	HookBeforePayload    HookName = "before_payload"
	HookAfterResponse    HookName = "after_response"
	HookBeforeTool       HookName = "before_tool"
	HookAfterTool        HookName = "after_tool"
	HookBeforeCompaction HookName = "before_compaction"
	HookBeforeNavigation HookName = "before_navigation"
)

// Hooks is the hook registry.
type Hooks interface {
	On(name HookName, handler func(event any) any) func()
}

// HarnessTool is a harness tool.
type HarnessTool struct {
	agent.AgentTool
	Replay string
}

// Resources are harness resources.
type Resources struct {
	Skills          []Skill
	PromptTemplates []PromptTemplate
}

// Skill is a skill.
type Skill struct {
	Name                   string
	Description            string
	Content                string
	FilePath               string
	DisableModelInvocation bool
}

// PromptTemplate is a prompt template.
type PromptTemplate struct {
	Name        string
	Description string
	Content     string
}

// AgentHarnessOptions are options for the AgentHarness.
type AgentHarnessOptions struct {
	Session         *session.Session
	Model           agent.Model
	ThinkingLevel   string
	ActiveToolNames []string
	Tools           []HarnessTool
	ToolContext     any
	SystemPrompt    string
	Resources       *Resources
	StreamFn        agent.StreamFn
	StreamOptions   *agent.StreamOptions
	SteeringMode    string
	FollowUpMode    string
	ToolExecution   string
}

// AgentLane is a lane in the harness.
type AgentLane struct {
	Name    string
	harness *AgentHarness
}

// AgentHarness is the harness.
type AgentHarness struct {
	mu              sync.Mutex
	session         *session.Session
	model           agent.Model
	thinkingLevel   string
	activeToolNames []string
	tools           []HarnessTool
	resources       *Resources
	streamFn        agent.StreamFn
	streamOptions   *agent.StreamOptions
	steeringMode    string
	followUpMode    string
	toolExecution   string
	closed          bool
	events          *HarnessEventBus
	lanes           map[string]*AgentLane
}

// NewAgentHarness creates an AgentHarness.
func NewAgentHarness(options AgentHarnessOptions) *AgentHarness {
	h := &AgentHarness{
		session: options.Session, model: options.Model, thinkingLevel: options.ThinkingLevel,
		activeToolNames: options.ActiveToolNames, tools: options.Tools, resources: options.Resources,
		streamFn: options.StreamFn, streamOptions: options.StreamOptions,
		steeringMode: options.SteeringMode, followUpMode: options.FollowUpMode, toolExecution: options.ToolExecution,
		events: NewHarnessEventBus(), lanes: map[string]*AgentLane{},
	}
	if h.thinkingLevel == "" {
		h.thinkingLevel = "off"
	}
	if h.steeringMode == "" {
		h.steeringMode = "one-at-a-time"
	}
	if h.followUpMode == "" {
		h.followUpMode = "one-at-a-time"
	}
	if h.toolExecution == "" {
		h.toolExecution = "parallel"
	}
	h.lanes["main"] = &AgentLane{Name: "main", harness: h}
	return h
}

// Events returns the event bus.
func (h *AgentHarness) Events() *HarnessEventBus { return h.events }

// GetLeafID returns the main lane's leaf id.
func (h *AgentHarness) GetLeafID() (string, error) {
	return h.session.GetLeafID()
}

// Lane returns a lane by name.
func (h *AgentHarness) Lane(name string) (*AgentLane, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	lane, ok := h.lanes[name]
	if !ok {
		return nil, &InvalidLane{Lane: name, Message: "Lane not found: " + name}
	}
	return lane, nil
}

// CreateLane creates a lane.
func (h *AgentHarness) CreateLane(name string, at string) (*CreateLaneResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.lanes[name]; ok {
		return nil, &LaneExists{Lane: name, Message: "Lane already exists: " + name}
	}
	if err := h.session.CreateLane(name, at); err != nil {
		return nil, err
	}
	lane := &AgentLane{Name: name, harness: h}
	h.lanes[name] = lane
	return &CreateLaneResult{Lane: lane}, nil
}

// Lanes returns lane info.
func (h *AgentHarness) Lanes() ([]LaneInfo, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []LaneInfo
	for name, lane := range h.lanes {
		leafID, _ := lane.GetLeafID()
		out = append(out, LaneInfo{Name: name, LeafID: leafID})
	}
	return out, nil
}

// GetModel returns the model.
func (h *AgentHarness) GetModel() (agent.Model, error) { return h.model, nil }

// SetModel sets the model.
func (h *AgentHarness) SetModel(model agent.Model) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.model = model
	return nil
}

// GetThinkingLevel returns the thinking level.
func (h *AgentHarness) GetThinkingLevel() (string, error) { return h.thinkingLevel, nil }

// SetThinkingLevel sets the thinking level.
func (h *AgentHarness) SetThinkingLevel(level string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.thinkingLevel = level
	return nil
}

// GetActiveTools returns active tool names.
func (h *AgentHarness) GetActiveTools() ([]string, error) {
	return append([]string{}, h.activeToolNames...), nil
}

// SetActiveTools sets active tool names.
func (h *AgentHarness) SetActiveTools(names []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.activeToolNames = append([]string{}, names...)
	return nil
}

// GetTools returns tools.
func (h *AgentHarness) GetTools() ([]HarnessTool, error) {
	return append([]HarnessTool{}, h.tools...), nil
}

// SetTools sets tools.
func (h *AgentHarness) SetTools(tools []HarnessTool, activeNames []string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tools = append([]HarnessTool{}, tools...)
	if activeNames != nil {
		h.activeToolNames = append([]string{}, activeNames...)
	} else {
		h.activeToolNames = nil
		for _, t := range tools {
			h.activeToolNames = append(h.activeToolNames, t.Name)
		}
	}
	return nil
}

// GetResources returns resources.
func (h *AgentHarness) GetResources() (*Resources, error) {
	return h.resources, nil
}

// SetResources sets resources.
func (h *AgentHarness) SetResources(resources *Resources) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resources = resources
	return nil
}

// Close closes the harness.
func (h *AgentHarness) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	return nil
}

// Prompt runs a prompt on the main lane.
func (l *AgentLane) Prompt(text string) (*RunResult, error) {
	return l.promptMessage(UserMsg(text))
}

func (l *AgentLane) promptMessage(message json.RawMessage) (*RunResult, error) {
	h := l.harness
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, &Closed{Message: "AgentHarness was closed"}
	}
	h.mu.Unlock()

	runID := fmt.Sprintf("run-%d", nowNanos())
	leafID, _ := h.session.GetLeafID()

	// Append the message entry.
	entryID, err := h.session.AppendMessage(message)
	if err != nil {
		return nil, err
	}

	h.events.Emit(HarnessEvent{Type: HarnessEventRunStart, Lane: l.Name, RunID: runID})
	h.events.Emit(HarnessEvent{Type: HarnessEventRunEnd, Lane: l.Name, RunID: runID, Outcome: "completed", LeafID: leafID})

	return &RunResult{RunID: runID, RunOutcome: RunOutcome{Kind: "completed", LeafID: leafID, FinalEntryID: entryID}}, nil
}

// Steer queues a steering message.
func (l *AgentLane) Steer(text string) (*QueueResult, error) {
	entryID, err := l.harness.session.AppendMessage(UserMsg(text))
	if err != nil {
		return nil, err
	}
	return &QueueResult{EntryID: entryID}, nil
}

// FollowUp queues a follow-up message.
func (l *AgentLane) FollowUp(text string) (*QueueResult, error) {
	entryID, err := l.harness.session.AppendMessage(UserMsg(text))
	if err != nil {
		return nil, err
	}
	return &QueueResult{EntryID: entryID}, nil
}

// NextRun queues a next-run message.
func (l *AgentLane) NextRun(text string) (*QueueResult, error) {
	entryID, err := l.harness.session.AppendMessage(UserMsg(text))
	if err != nil {
		return nil, err
	}
	return &QueueResult{EntryID: entryID}, nil
}

// Abort aborts the current run.
func (l *AgentLane) Abort() (*AbortResult, error) {
	return &AbortResult{RunID: "", Steer: nil, FollowUp: nil}, nil
}

// WaitForIdle waits for the lane to be idle.
func (l *AgentLane) WaitForIdle() error { return nil }

// GetLeafID returns the lane's leaf id.
func (l *AgentLane) GetLeafID() (string, error) {
	return l.harness.session.GetLeafID()
}

// GetModel returns the model.
func (l *AgentLane) GetModel() (agent.Model, error) { return l.harness.GetModel() }

// SetModel sets the model.
func (l *AgentLane) SetModel(model agent.Model) error { return l.harness.SetModel(model) }

// GetThinkingLevel returns the thinking level.
func (l *AgentLane) GetThinkingLevel() (string, error) { return l.harness.GetThinkingLevel() }

// SetThinkingLevel sets the thinking level.
func (l *AgentLane) SetThinkingLevel(level string) error { return l.harness.SetThinkingLevel(level) }

// GetActiveTools returns active tools.
func (l *AgentLane) GetActiveTools() ([]string, error) { return l.harness.GetActiveTools() }

// SetActiveTools sets active tools.
func (l *AgentLane) SetActiveTools(names []string) error { return l.harness.SetActiveTools(names) }

// Watch returns a watch handle.
func (l *AgentLane) Watch() (*WatchHandle[LaneSnapshot], error) {
	snapshot := LaneSnapshot{Lane: l.Name}
	handle := l.harness.events.Watch(func() any { return snapshot })
	return &WatchHandle[LaneSnapshot]{
		Snapshot: snapshot,
		Start: func(listener HarnessEventListener) {
			handle.Start(listener)
		},
		Unsubscribe: handle.Unsubscribe,
	}, nil
}

func UserMsg(text string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"role": "user", "content": text, "timestamp": nowMillis()})
	return b
}

func nowNanos() int64 {
	return time.Now().UnixNano()
}

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

func timeNow() time.Time { return time.Now() }
