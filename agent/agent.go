package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// AgentState is the public agent state.
type AgentState struct {
	SystemPrompt     string
	Model            Model
	ThinkingLevel    ThinkingLevel
	Tools            []AgentTool
	Messages         []Message
	IsStreaming      bool
	StreamingMessage *Message
	PendingToolCalls map[string]bool
	ErrorMessage     string
}

// AgentOptions are options for constructing an Agent.
type AgentOptions struct {
	InitialState               *AgentState
	ConvertToLlm               func(messages []Message) ([]Message, error)
	TransformContext           func(messages []Message, ctx context.Context) ([]Message, error)
	StreamFn                   StreamFn
	GetAPIKey                  func(provider string) (string, error)
	BeforeToolCall             func(context BeforeToolCallContext, ctx context.Context) (*BeforeToolCallResult, error)
	AfterToolCall              func(context AfterToolCallContext, ctx context.Context) (*AfterToolCallResult, error)
	ShouldStopAfterTurn        func(context ShouldStopAfterTurnContext, ctx context.Context) (bool, error)
	PrepareNextTurn            func(ctx context.Context) (*AgentLoopTurnUpdate, error)
	PrepareNextTurnWithContext func(context PrepareNextTurnContext, ctx context.Context) (*AgentLoopTurnUpdate, error)
	SteeringMode               QueueMode
	FollowUpMode               QueueMode
	SessionID                  string
	ToolExecution              ToolExecutionMode
	StreamOptions              *StreamOptions
}

// AgentListener receives agent events.
type AgentListener func(event AgentEvent, ctx context.Context) error

type pendingMessageQueue struct {
	messages []Message
	mode     QueueMode
}

func (q *pendingMessageQueue) enqueue(message Message) {
	q.messages = append(q.messages, message)
}

func (q *pendingMessageQueue) hasItems() bool {
	return len(q.messages) > 0
}

func (q *pendingMessageQueue) drain() []Message {
	if q.mode == QueueModeAll {
		drained := append([]Message{}, q.messages...)
		q.messages = nil
		return drained
	}
	if len(q.messages) == 0 {
		return nil
	}
	first := q.messages[0]
	q.messages = q.messages[1:]
	return []Message{first}
}

func (q *pendingMessageQueue) clear() {
	q.messages = nil
}

// Agent is a stateful wrapper around the low-level agent loop.
type Agent struct {
	mu sync.Mutex

	state AgentState

	listeners []AgentListener

	steeringQueue pendingMessageQueue
	followUpQueue pendingMessageQueue

	convertToLlm               func(messages []Message) ([]Message, error)
	transformContext           func(messages []Message, ctx context.Context) ([]Message, error)
	streamFunction             StreamFn
	getAPIKey                  func(provider string) (string, error)
	beforeToolCall             func(context BeforeToolCallContext, ctx context.Context) (*BeforeToolCallResult, error)
	afterToolCall              func(context AfterToolCallContext, ctx context.Context) (*AfterToolCallResult, error)
	shouldStopAfterTurn        func(context ShouldStopAfterTurnContext, ctx context.Context) (bool, error)
	prepareNextTurn            func(ctx context.Context) (*AgentLoopTurnUpdate, error)
	prepareNextTurnWithContext func(context PrepareNextTurnContext, ctx context.Context) (*AgentLoopTurnUpdate, error)

	sessionID     string
	toolExecution ToolExecutionMode
	streamOptions *StreamOptions

	activeRun *activeRun
}

type activeRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// NewAgent creates an Agent.
func NewAgent(options AgentOptions) *Agent {
	state := AgentState{}
	if options.InitialState != nil {
		state = *options.InitialState
		if state.Tools != nil {
			state.Tools = append([]AgentTool{}, state.Tools...)
		}
		if state.Messages != nil {
			state.Messages = append([]Message{}, state.Messages...)
		}
	}
	if state.ThinkingLevel == "" {
		state.ThinkingLevel = ThinkingOff
	}
	if state.PendingToolCalls == nil {
		state.PendingToolCalls = map[string]bool{}
	}

	a := &Agent{
		state:                      state,
		convertToLlm:               options.ConvertToLlm,
		transformContext:           options.TransformContext,
		streamFunction:             options.StreamFn,
		getAPIKey:                  options.GetAPIKey,
		beforeToolCall:             options.BeforeToolCall,
		afterToolCall:              options.AfterToolCall,
		shouldStopAfterTurn:        options.ShouldStopAfterTurn,
		prepareNextTurn:            options.PrepareNextTurn,
		prepareNextTurnWithContext: options.PrepareNextTurnWithContext,
		sessionID:                  options.SessionID,
		toolExecution:              options.ToolExecution,
		streamOptions:              options.StreamOptions,
	}
	if a.toolExecution == "" {
		a.toolExecution = ToolExecutionParallel
	}
	a.steeringQueue.mode = options.SteeringMode
	if a.steeringQueue.mode == "" {
		a.steeringQueue.mode = QueueModeOneAtATime
	}
	a.followUpQueue.mode = options.FollowUpMode
	if a.followUpQueue.mode == "" {
		a.followUpQueue.mode = QueueModeOneAtATime
	}
	return a
}

// State returns the current agent state.
func (a *Agent) State() *AgentState {
	return &a.state
}

// Subscribe registers a listener and returns an unsubscribe function.
func (a *Agent) Subscribe(listener AgentListener) func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.listeners = append(a.listeners, listener)
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for i, l := range a.listeners {
			if &l == &listener {
				a.listeners = append(a.listeners[:i], a.listeners[i+1:]...)
				break
			}
		}
	}
}

// Steer queues a message to be injected after the current assistant turn.
func (a *Agent) Steer(message Message) {
	a.steeringQueue.enqueue(message)
}

// FollowUp queues a message to run only after the agent would otherwise stop.
func (a *Agent) FollowUp(message Message) {
	a.followUpQueue.enqueue(message)
}

// ClearSteeringQueue removes all queued steering messages.
func (a *Agent) ClearSteeringQueue() {
	a.steeringQueue.clear()
}

// ClearFollowUpQueue removes all queued follow-up messages.
func (a *Agent) ClearFollowUpQueue() {
	a.followUpQueue.clear()
}

// ClearAllQueues removes all queued messages.
func (a *Agent) ClearAllQueues() {
	a.ClearSteeringQueue()
	a.ClearFollowUpQueue()
}

// HasQueuedMessages returns true when either queue has pending messages.
func (a *Agent) HasQueuedMessages() bool {
	return a.steeringQueue.hasItems() || a.followUpQueue.hasItems()
}

// Abort aborts the current run, if one is active.
func (a *Agent) Abort() {
	a.mu.Lock()
	run := a.activeRun
	a.mu.Unlock()
	if run != nil {
		run.cancel()
	}
}

// WaitForIdle resolves when the current run has finished.
func (a *Agent) WaitForIdle() {
	a.mu.Lock()
	run := a.activeRun
	a.mu.Unlock()
	if run != nil {
		<-run.done
	}
}

// Reset clears transcript state, runtime state, and queued messages.
func (a *Agent) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activeRun != nil {
		return errors.New("Agent is already processing. Wait for completion before resetting.")
	}
	a.state.Messages = nil
	a.state.IsStreaming = false
	a.state.StreamingMessage = nil
	a.state.PendingToolCalls = map[string]bool{}
	a.state.ErrorMessage = ""
	a.followUpQueue.clear()
	a.steeringQueue.clear()
	return nil
}

// Prompt starts a new prompt from text or a message.
func (a *Agent) Prompt(ctx context.Context, input string) error {
	return a.PromptMessage(ctx, UserMsg(input))
}

// PromptMessage starts a new prompt from a message.
func (a *Agent) PromptMessage(ctx context.Context, message Message) error {
	a.mu.Lock()
	if a.activeRun != nil {
		a.mu.Unlock()
		return errors.New("Agent is already processing a prompt. Use Steer() or FollowUp() to queue messages, or wait for completion.")
	}
	a.mu.Unlock()
	return a.runPromptMessages(ctx, []Message{message}, false)
}

// Continue continues from the current transcript.
func (a *Agent) Continue(ctx context.Context) error {
	a.mu.Lock()
	if a.activeRun != nil {
		a.mu.Unlock()
		return errors.New("Agent is already processing. Wait for completion before continuing.")
	}
	a.mu.Unlock()

	lastMessage := a.state.Messages[len(a.state.Messages)-1]
	if lastMessage.Role == RoleAssistant {
		queuedSteering := a.steeringQueue.drain()
		if len(queuedSteering) > 0 {
			return a.runPromptMessages(ctx, queuedSteering, true)
		}
		queuedFollowUps := a.followUpQueue.drain()
		if len(queuedFollowUps) > 0 {
			return a.runPromptMessages(ctx, queuedFollowUps, false)
		}
		return errors.New("Cannot continue from message role: assistant")
	}
	return a.runContinuation(ctx)
}

func (a *Agent) runPromptMessages(ctx context.Context, messages []Message, skipInitialSteeringPoll bool) error {
	return a.runWithLifecycle(ctx, func(runCtx context.Context) error {
		_, err := RunAgentLoop(runCtx, messages, a.createContextSnapshot(), a.createLoopConfig(skipInitialSteeringPoll), func(event AgentEvent) error {
			return a.processEvents(event, runCtx)
		})
		return err
	})
}

func (a *Agent) runContinuation(ctx context.Context) error {
	return a.runWithLifecycle(ctx, func(runCtx context.Context) error {
		_, err := RunAgentLoopContinue(runCtx, a.createContextSnapshot(), a.createLoopConfig(false), func(event AgentEvent) error {
			return a.processEvents(event, runCtx)
		})
		return err
	})
}

func (a *Agent) createContextSnapshot() AgentContext {
	return AgentContext{
		SystemPrompt: a.state.SystemPrompt,
		Messages:     append([]Message{}, a.state.Messages...),
		Tools:        append([]AgentTool{}, a.state.Tools...),
	}
}

func (a *Agent) createLoopConfig(skipInitialSteeringPoll bool) AgentLoopConfig {
	config := AgentLoopConfig{
		Model:            a.state.Model,
		ConvertToLlm:     a.convertToLlm,
		TransformContext: a.transformContext,
		GetAPIKey:        a.getAPIKey,
		ToolExecution:    a.toolExecution,
		BeforeToolCall:   a.beforeToolCall,
		AfterToolCall:    a.afterToolCall,
		StreamFn:         a.streamFunction,
		StreamOptions:    a.streamOptions,
	}
	if config.ConvertToLlm == nil {
		config.ConvertToLlm = defaultConvertToLlm
	}
	if config.StreamFn == nil {
		config.StreamFn = GetDefaultStreamFn()
	}
	if config.StreamOptions == nil {
		config.StreamOptions = &StreamOptions{}
	}
	config.StreamOptions = cloneStreamOptions(config.StreamOptions)
	config.StreamOptions.SessionID = a.sessionID

	if a.shouldStopAfterTurn != nil {
		config.ShouldStopAfterTurn = func(context ShouldStopAfterTurnContext) (bool, error) {
			return a.shouldStopAfterTurn(context, a.signal())
		}
	}
	if a.prepareNextTurnWithContext != nil || a.prepareNextTurn != nil {
		config.PrepareNextTurn = func(context PrepareNextTurnContext) (*AgentLoopTurnUpdate, error) {
			if a.prepareNextTurnWithContext != nil {
				return a.prepareNextTurnWithContext(context, a.signal())
			}
			return a.prepareNextTurn(a.signal())
		}
	}

	skip := skipInitialSteeringPoll
	config.GetSteeringMessages = func() ([]Message, error) {
		if skip {
			skip = false
			return nil, nil
		}
		return a.steeringQueue.drain(), nil
	}
	config.GetFollowUpMessages = func() ([]Message, error) {
		return a.followUpQueue.drain(), nil
	}
	return config
}

func (a *Agent) signal() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.activeRun != nil {
		return a.activeRun.ctx
	}
	return context.Background()
}

func (a *Agent) runWithLifecycle(ctx context.Context, executor func(ctx context.Context) error) error {
	a.mu.Lock()
	if a.activeRun != nil {
		a.mu.Unlock()
		return errors.New("Agent is already processing.")
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	a.activeRun = &activeRun{ctx: runCtx, cancel: cancel, done: done}
	a.state.IsStreaming = true
	a.state.StreamingMessage = nil
	a.state.ErrorMessage = ""
	a.mu.Unlock()

	var runErr error
	func() {
		defer close(done)
		defer func() {
			a.mu.Lock()
			a.state.IsStreaming = false
			a.state.StreamingMessage = nil
			a.state.PendingToolCalls = map[string]bool{}
			a.activeRun = nil
			a.mu.Unlock()
		}()
		runErr = executor(runCtx)
	}()

	if runErr != nil {
		aborted := runCtx.Err() != nil
		stop := StopReasonError
		if aborted {
			stop = StopReasonAborted
		}
		failureMessage := errorAssistantMessage(a.state.Model, runErr.Error(), stop)
		_ = a.processEvents(AgentEvent{Type: EventMessageStart, MessageEvent: failureMessage}, runCtx)
		_ = a.processEvents(AgentEvent{Type: EventMessageEnd, MessageEvent: failureMessage}, runCtx)
		_ = a.processEvents(AgentEvent{Type: EventTurnEnd, Message: failureMessage, ToolResults: []Message{}}, runCtx)
		_ = a.processEvents(AgentEvent{Type: EventAgentEnd, Messages: []Message{failureMessage}}, runCtx)
	}
	return runErr
}

func (a *Agent) processEvents(event AgentEvent, ctx context.Context) error {
	switch event.Type {
	case EventMessageStart:
		a.state.StreamingMessage = &event.MessageEvent
	case EventMessageUpdate:
		a.state.StreamingMessage = &event.MessageEvent
	case EventMessageEnd:
		a.state.StreamingMessage = nil
		a.state.Messages = append(a.state.Messages, event.MessageEvent)
	case EventToolExecutionStart:
		a.state.PendingToolCalls[event.ToolCallID] = true
	case EventToolExecutionEnd:
		delete(a.state.PendingToolCalls, event.ToolCallID)
	case EventTurnEnd:
		if event.Message.Role == RoleAssistant && event.Message.ErrorMessage != "" {
			a.state.ErrorMessage = event.Message.ErrorMessage
		}
	case EventAgentEnd:
		a.state.StreamingMessage = nil
	}

	a.mu.Lock()
	listeners := append([]AgentListener{}, a.listeners...)
	a.mu.Unlock()
	for _, listener := range listeners {
		if err := listener(event, ctx); err != nil {
			return err
		}
	}
	return nil
}

func defaultConvertToLlm(messages []Message) ([]Message, error) {
	var out []Message
	for _, m := range messages {
		if m.Role == RoleUser || m.Role == RoleAssistant || m.Role == RoleToolResult {
			out = append(out, m)
		}
	}
	return out, nil
}

var _ = json.Marshal
