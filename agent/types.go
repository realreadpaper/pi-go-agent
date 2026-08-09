package agent

import (
	"context"
	"encoding/json"
	"time"
)

// ThinkingLevel is the reasoning level for models that support it.
type ThinkingLevel string

const (
	ThinkingOff     ThinkingLevel = "off"
	ThinkingMinimal ThinkingLevel = "minimal"
	ThinkingLow     ThinkingLevel = "low"
	ThinkingMedium  ThinkingLevel = "medium"
	ThinkingHigh    ThinkingLevel = "high"
	ThinkingXHigh   ThinkingLevel = "xhigh"
	ThinkingMax     ThinkingLevel = "max"
)

// ToolExecutionMode controls how tool calls from a single assistant message are executed.
type ToolExecutionMode string

const (
	ToolExecutionSequential ToolExecutionMode = "sequential"
	ToolExecutionParallel   ToolExecutionMode = "parallel"
)

// QueueMode controls how many queued user messages are injected at a drain point.
type QueueMode string

const (
	QueueModeAll        QueueMode = "all"
	QueueModeOneAtATime QueueMode = "one-at-a-time"
)

// Transport is the preferred transport for a provider request.
type Transport string

const (
	TransportSSE             Transport = "sse"
	TransportWebSocket       Transport = "websocket"
	TransportWebSocketCached Transport = "websocket-cached"
	TransportAuto            Transport = "auto"
)

// StopReason is the reason an assistant message stopped.
type StopReason string

const (
	StopReasonPending  StopReason = "pending"
	StopReasonStop     StopReason = "stop"
	StopReasonLength   StopReason = "length"
	StopReasonToolUse  StopReason = "toolUse"
	StopReasonError    StopReason = "error"
	StopReasonAborted  StopReason = "aborted"
	StopReasonDeferred StopReason = "deferred"
)

// ContentBlockType is the discriminator for a content block.
type ContentBlockType string

const (
	ContentText     ContentBlockType = "text"
	ContentThinking ContentBlockType = "thinking"
	ContentImage    ContentBlockType = "image"
	ContentToolCall ContentBlockType = "toolCall"
)

// ContentBlock is a union of text, thinking, image, and toolCall blocks.
type ContentBlock struct {
	Type ContentBlockType `json:"type"`

	// Text
	Text          string `json:"text,omitempty"`
	TextSignature string `json:"textSignature,omitempty"`

	// Thinking
	Thinking          string `json:"thinking,omitempty"`
	ThinkingSignature string `json:"thinkingSignature,omitempty"`
	Redacted          bool   `json:"redacted,omitempty"`

	// Image
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`

	// ToolCall
	ID               string         `json:"id,omitempty"`
	Name             string         `json:"name,omitempty"`
	Arguments        map[string]any `json:"arguments,omitempty"`
	ThoughtSignature string         `json:"thoughtSignature,omitempty"`
	Namespace        string         `json:"namespace,omitempty"`
}

// TextBlock returns a text content block.
func TextBlock(text string) ContentBlock {
	return ContentBlock{Type: ContentText, Text: text}
}

// ThinkingBlock returns a thinking content block.
func ThinkingBlock(thinking string) ContentBlock {
	return ContentBlock{Type: ContentThinking, Thinking: thinking}
}

// ImageBlock returns an image content block.
func ImageBlock(data, mimeType string) ContentBlock {
	return ContentBlock{Type: ContentImage, Data: data, MimeType: mimeType}
}

// ToolCallBlock returns a tool call content block.
func ToolCallBlock(id, name string, args map[string]any) ContentBlock {
	return ContentBlock{Type: ContentToolCall, ID: id, Name: name, Arguments: args}
}

// Usage is token usage for a message.
type Usage struct {
	Input        int  `json:"input"`
	Output       int  `json:"output"`
	CacheRead    int  `json:"cacheRead"`
	CacheWrite   int  `json:"cacheWrite"`
	CacheWrite1h int  `json:"cacheWrite1h,omitempty"`
	Reasoning    int  `json:"reasoning,omitempty"`
	TotalTokens  int  `json:"totalTokens"`
	Cost         Cost `json:"cost"`
}

// Cost is a monetary cost breakdown.
type Cost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// EmptyUsage returns a zeroed Usage value.
func EmptyUsage() Usage {
	return Usage{Cost: Cost{}}
}

// MessageRole is the discriminator for a message.
type MessageRole string

const (
	RoleUser       MessageRole = "user"
	RoleAssistant  MessageRole = "assistant"
	RoleToolResult MessageRole = "toolResult"
)

// Message is a union of user, assistant, and toolResult messages.
type Message struct {
	Role MessageRole `json:"role"`

	// User
	Content   json.RawMessage `json:"content,omitempty"`
	Timestamp int64           `json:"timestamp"`

	// Assistant
	API           string     `json:"api,omitempty"`
	Provider      string     `json:"provider,omitempty"`
	Model         string     `json:"model,omitempty"`
	ResponseModel string     `json:"responseModel,omitempty"`
	ResponseID    string     `json:"responseId,omitempty"`
	Usage         *Usage     `json:"usage,omitempty"`
	StopReason    StopReason `json:"stopReason,omitempty"`
	ErrorMessage  string     `json:"errorMessage,omitempty"`
	RawStopReason string     `json:"rawStopReason,omitempty"`
	EndTurn       bool       `json:"endTurn,omitempty"`

	// ToolResult
	ToolCallID     string   `json:"toolCallId,omitempty"`
	ToolName       string   `json:"toolName,omitempty"`
	IsError        bool     `json:"isError,omitempty"`
	AddedToolNames []string `json:"addedToolNames,omitempty"`
}

// UserMsg returns a user message with string content.
func UserMsg(content string) Message {
	return Message{Role: RoleUser, Content: json.RawMessage(escapeJSON(content)), Timestamp: nowMillis()}
}

// UserMsgBlocks returns a user message with content blocks.
func UserMsgBlocks(blocks []ContentBlock) Message {
	return Message{Role: RoleUser, Content: mustJSON(blocks), Timestamp: nowMillis()}
}

// AssistantMsg returns an assistant message.
func AssistantMsg(content []ContentBlock, api, provider, model string, usage Usage, stop StopReason) Message {
	return Message{
		Role: RoleAssistant, Content: mustJSON(content), API: api, Provider: provider, Model: model,
		Usage: &usage, StopReason: stop, Timestamp: nowMillis(),
	}
}

// ToolResultMsg returns a tool result message.
func ToolResultMsg(toolCallID, toolName string, content []ContentBlock, isError bool) Message {
	return Message{
		Role: RoleToolResult, ToolCallID: toolCallID, ToolName: toolName,
		Content: mustJSON(content), IsError: isError, Timestamp: nowMillis(),
	}
}

// Model describes a model for the agent runtime.
type Model struct {
	ID            string
	Name          string
	API           string
	Provider      string
	BaseURL       string
	Reasoning     bool
	Input         []string
	ContextWindow int
	MaxTokens     int
	Headers       map[string]string
}

// LLMContext is the LLM request context.
type LLMContext struct {
	SystemPrompt string
	Messages     []Message
	Tools        []Tool
}

// Tool is a tool definition.
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]any
}

// AgentToolResult is the result produced by a tool.
type AgentToolResult struct {
	Content        []ContentBlock
	Details        any
	Usage          *Usage
	AddedToolNames []string
	Terminate      bool
}

// AgentToolUpdateCallback streams partial execution updates.
type AgentToolUpdateCallback func(partial AgentToolResult)

// AgentTool is a tool definition used by the agent runtime.
type AgentTool struct {
	Name          string
	Label         string
	Description   string
	Parameters    map[string]any
	PrepareArgs   func(args map[string]any) map[string]any
	Execute       func(ctx context.Context, toolCallID string, params map[string]any, onUpdate AgentToolUpdateCallback) (AgentToolResult, error)
	ExecutionMode ToolExecutionMode
}

// StreamFn is the stream function used by the agent loop.
type StreamFn func(ctx context.Context, model Model, context LLMContext, options *StreamOptions) (*AssistantMessageEventStream, error)

// StreamOptions are options for a stream function call.
type StreamOptions struct {
	APIKey          string
	Signal          context.Context
	Temperature     *float64
	MaxTokens       *int
	Reasoning       *ThinkingLevel
	SessionID       string
	Headers         map[string]string
	Metadata        map[string]any
	Transport       Transport
	MaxRetryDelayMs *int
	MaxRetries      *int
	TimeoutMs       *int
	ThinkingBudgets map[ThinkingLevel]int
	OnPayload       func(params map[string]any, model Model) (map[string]any, error)
	OnResponse      func(status int, headers map[string]string, model Model) error
}

// AgentEvent is an event emitted by the agent.
type AgentEvent struct {
	Type string

	// agent_end
	Messages []Message

	// turn_end
	Message     Message
	ToolResults []Message

	// message_start / message_update / message_end
	MessageEvent   Message
	AssistantEvent *AssistantMessageEvent

	// tool_execution_start / tool_execution_update / tool_execution_end
	ToolCallID    string
	ToolName      string
	Args          any
	PartialResult any
	Result        any
	IsError       bool
}

// AgentEventType constants.
const (
	EventAgentStart          = "agent_start"
	EventAgentEnd            = "agent_end"
	EventTurnStart           = "turn_start"
	EventTurnEnd             = "turn_end"
	EventMessageStart        = "message_start"
	EventMessageUpdate       = "message_update"
	EventMessageEnd          = "message_end"
	EventToolExecutionStart  = "tool_execution_start"
	EventToolExecutionUpdate = "tool_execution_update"
	EventToolExecutionEnd    = "tool_execution_end"
)

// ToolCall is a tool call content block emitted by an assistant message.
type ToolCall struct {
	Type             string         `json:"type"`
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Arguments        map[string]any `json:"arguments"`
	ThoughtSignature string         `json:"thoughtSignature,omitempty"`
	Namespace        string         `json:"namespace,omitempty"`
}

// AssistantMessage is an assistant message used by the event stream.
type AssistantMessage struct {
	Role          string         `json:"role"`
	Content       []ContentBlock `json:"content"`
	API           string         `json:"api"`
	Provider      string         `json:"provider"`
	Model         string         `json:"model"`
	ResponseModel string         `json:"responseModel,omitempty"`
	ResponseID    string         `json:"responseId,omitempty"`
	Usage         Usage          `json:"usage"`
	StopReason    StopReason     `json:"stopReason"`
	ErrorMessage  string         `json:"errorMessage,omitempty"`
	RawStopReason string         `json:"rawStopReason,omitempty"`
	EndTurn       bool           `json:"endTurn,omitempty"`
	Timestamp     int64          `json:"timestamp"`
}

// AssistantMessageEvent is an event from an assistant message stream.
type AssistantMessageEvent struct {
	Type         string
	ContentIndex int
	Delta        string
	Content      string
	ToolCall     *ToolCall
	Reason       StopReason
	Message      *AssistantMessage
	Error        *AssistantMessage
}

// AssistantMessageEventType constants.
const (
	AssistantEventStart         = "start"
	AssistantEventTextStart     = "text_start"
	AssistantEventTextDelta     = "text_delta"
	AssistantEventTextEnd       = "text_end"
	AssistantEventThinkingStart = "thinking_start"
	AssistantEventThinkingDelta = "thinking_delta"
	AssistantEventThinkingEnd   = "thinking_end"
	AssistantEventToolCallStart = "toolcall_start"
	AssistantEventToolCallDelta = "toolcall_delta"
	AssistantEventToolCallEnd   = "toolcall_end"
	AssistantEventDone          = "done"
	AssistantEventError         = "error"
)

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

func escapeJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
