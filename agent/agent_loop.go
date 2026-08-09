package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// AgentEventSink receives agent events.
type AgentEventSink func(event AgentEvent) error

// AgentLoopConfig is the configuration for the agent loop.
type AgentLoopConfig struct {
	Model Model

	// ConvertToLlm converts AgentMessage[] to LLM-compatible Message[].
	ConvertToLlm func(messages []Message) ([]Message, error)

	// TransformContext optionally transforms the context before ConvertToLlm.
	TransformContext func(messages []Message, ctx context.Context) ([]Message, error)

	// GetAPIKey resolves an API key dynamically for each LLM call.
	GetAPIKey func(provider string) (string, error)

	// ShouldStopAfterTurn returns true to stop after the current turn.
	ShouldStopAfterTurn func(context ShouldStopAfterTurnContext) (bool, error)

	// PrepareNextTurn returns replacement context/model/thinking state.
	PrepareNextTurn func(context PrepareNextTurnContext) (*AgentLoopTurnUpdate, error)

	// GetSteeringMessages returns steering messages to inject mid-run.
	GetSteeringMessages func() ([]Message, error)

	// GetFollowUpMessages returns follow-up messages to process after stopping.
	GetFollowUpMessages func() ([]Message, error)

	// ToolExecution is the tool execution mode.
	ToolExecution ToolExecutionMode

	// BeforeToolCall runs before a tool is executed.
	BeforeToolCall func(context BeforeToolCallContext, ctx context.Context) (*BeforeToolCallResult, error)

	// AfterToolCall runs after a tool finishes executing.
	AfterToolCall func(context AfterToolCallContext, ctx context.Context) (*AfterToolCallResult, error)

	// StreamFn is the stream function. Defaults to the configured default.
	StreamFn StreamFn

	// StreamOptions are forwarded to the stream function.
	StreamOptions *StreamOptions
}

// ShouldStopAfterTurnContext is passed to ShouldStopAfterTurn.
type ShouldStopAfterTurnContext struct {
	Message     Message
	ToolResults []Message
	Context     *AgentContext
	NewMessages []Message
}

// PrepareNextTurnContext is passed to PrepareNextTurn.
type PrepareNextTurnContext struct {
	Message     Message
	ToolResults []Message
	Context     *AgentContext
	NewMessages []Message
}

// AgentLoopTurnUpdate is replacement runtime state for the next turn.
type AgentLoopTurnUpdate struct {
	Context       *AgentContext
	Model         *Model
	ThinkingLevel *ThinkingLevel
}

// BeforeToolCallContext is passed to BeforeToolCall.
type BeforeToolCallContext struct {
	AssistantMessage Message
	ToolCall         ToolCall
	Args             map[string]any
	Context          *AgentContext
}

// BeforeToolCallResult is returned from BeforeToolCall.
type BeforeToolCallResult struct {
	Block     bool
	Reason    string
	Terminate bool
}

// AfterToolCallContext is passed to AfterToolCall.
type AfterToolCallContext struct {
	AssistantMessage Message
	ToolCall         ToolCall
	Args             map[string]any
	Result           AgentToolResult
	IsError          bool
	Context          *AgentContext
}

// AfterToolCallResult is returned from AfterToolCall.
type AfterToolCallResult struct {
	Content   []ContentBlock
	Details   any
	IsError   *bool
	Usage     *Usage
	Terminate *bool
}

// AgentContext is a context snapshot passed into the agent loop.
type AgentContext struct {
	SystemPrompt string
	Messages     []Message
	Tools        []AgentTool
}

// RunAgentLoop starts an agent loop with a new prompt message.
func RunAgentLoop(ctx context.Context, prompts []Message, context AgentContext, config AgentLoopConfig, emit AgentEventSink) ([]Message, error) {
	newMessages := append([]Message{}, prompts...)
	currentContext := context
	currentContext.Messages = append(append([]Message{}, context.Messages...), prompts...)

	if err := emit(AgentEvent{Type: EventAgentStart}); err != nil {
		return newMessages, err
	}
	if err := emit(AgentEvent{Type: EventTurnStart}); err != nil {
		return newMessages, err
	}
	for _, prompt := range prompts {
		if err := emit(AgentEvent{Type: EventMessageStart, MessageEvent: prompt}); err != nil {
			return newMessages, err
		}
		if err := emit(AgentEvent{Type: EventMessageEnd, MessageEvent: prompt}); err != nil {
			return newMessages, err
		}
	}

	if err := runLoop(ctx, &currentContext, &newMessages, config, emit); err != nil {
		return newMessages, err
	}
	return newMessages, nil
}

// RunAgentLoopContinue continues an agent loop from the current context.
func RunAgentLoopContinue(ctx context.Context, context AgentContext, config AgentLoopConfig, emit AgentEventSink) ([]Message, error) {
	if len(context.Messages) == 0 {
		return nil, errors.New("Cannot continue: no messages in context")
	}
	if context.Messages[len(context.Messages)-1].Role == RoleAssistant {
		return nil, errors.New("Cannot continue from message role: assistant")
	}

	newMessages := []Message{}
	currentContext := context

	if err := emit(AgentEvent{Type: EventAgentStart}); err != nil {
		return newMessages, err
	}
	if err := emit(AgentEvent{Type: EventTurnStart}); err != nil {
		return newMessages, err
	}

	if err := runLoop(ctx, &currentContext, &newMessages, config, emit); err != nil {
		return newMessages, err
	}
	return newMessages, nil
}

func runLoop(ctx context.Context, currentContext *AgentContext, newMessages *[]Message, config AgentLoopConfig, emit AgentEventSink) error {
	firstTurn := true
	var pendingMessages []Message
	if config.GetSteeringMessages != nil {
		pendingMessages, _ = config.GetSteeringMessages()
	}

	for {
		hasMoreToolCalls := true

		for hasMoreToolCalls || len(pendingMessages) > 0 {
			if !firstTurn {
				if err := emit(AgentEvent{Type: EventTurnStart}); err != nil {
					return err
				}
			} else {
				firstTurn = false
			}

			if len(pendingMessages) > 0 {
				for _, message := range pendingMessages {
					if err := emit(AgentEvent{Type: EventMessageStart, MessageEvent: message}); err != nil {
						return err
					}
					if err := emit(AgentEvent{Type: EventMessageEnd, MessageEvent: message}); err != nil {
						return err
					}
					currentContext.Messages = append(currentContext.Messages, message)
					*newMessages = append(*newMessages, message)
				}
				pendingMessages = nil
			}

			message, err := streamAssistantResponse(ctx, currentContext, config, emit)
			if err != nil {
				return err
			}
			*newMessages = append(*newMessages, message)

			if message.StopReason == StopReasonError || message.StopReason == StopReasonAborted {
				if err := emit(AgentEvent{Type: EventTurnEnd, Message: message, ToolResults: []Message{}}); err != nil {
					return err
				}
				if err := emit(AgentEvent{Type: EventAgentEnd, Messages: *newMessages}); err != nil {
					return err
				}
				return nil
			}

			var toolCalls []ToolCall
			var blocks []ContentBlock
			_ = json.Unmarshal(message.Content, &blocks)
			for _, b := range blocks {
				if b.Type == ContentToolCall {
					toolCalls = append(toolCalls, ToolCall{Type: "toolCall", ID: b.ID, Name: b.Name, Arguments: b.Arguments})
				}
			}

			var toolResults []Message
			hasMoreToolCalls = false
			if len(toolCalls) > 0 {
				var executedToolBatch executedToolCallBatch
				if message.StopReason == StopReasonLength {
					executedToolBatch = failToolCallsFromTruncatedMessage(toolCalls, emit)
				} else {
					executedToolBatch = executeToolCalls(ctx, currentContext, message, config, emit)
				}
				toolResults = append(toolResults, executedToolBatch.messages...)
				hasMoreToolCalls = !executedToolBatch.terminate

				for _, result := range toolResults {
					currentContext.Messages = append(currentContext.Messages, result)
					*newMessages = append(*newMessages, result)
				}
			}

			if err := emit(AgentEvent{Type: EventTurnEnd, Message: message, ToolResults: toolResults}); err != nil {
				return err
			}

			if config.PrepareNextTurn != nil {
				nextTurnSnapshot, perr := config.PrepareNextTurn(PrepareNextTurnContext{
					Message: message, ToolResults: toolResults, Context: currentContext, NewMessages: *newMessages,
				})
				if perr == nil && nextTurnSnapshot != nil {
					if nextTurnSnapshot.Context != nil {
						*currentContext = *nextTurnSnapshot.Context
					}
					if nextTurnSnapshot.Model != nil {
						config.Model = *nextTurnSnapshot.Model
					}
					if nextTurnSnapshot.ThinkingLevel != nil {
						config.StreamOptions = cloneStreamOptions(config.StreamOptions)
						config.StreamOptions.Reasoning = nextTurnSnapshot.ThinkingLevel
					}
				}
			}

			if config.ShouldStopAfterTurn != nil {
				stop, serr := config.ShouldStopAfterTurn(ShouldStopAfterTurnContext{
					Message: message, ToolResults: toolResults, Context: currentContext, NewMessages: *newMessages,
				})
				if serr == nil && stop {
					if err := emit(AgentEvent{Type: EventAgentEnd, Messages: *newMessages}); err != nil {
						return err
					}
					return nil
				}
			}

			if config.GetSteeringMessages != nil {
				pendingMessages, _ = config.GetSteeringMessages()
			}
		}

		if config.GetFollowUpMessages != nil {
			followUpMessages, _ := config.GetFollowUpMessages()
			if len(followUpMessages) > 0 {
				pendingMessages = followUpMessages
				continue
			}
		}

		break
	}

	return emit(AgentEvent{Type: EventAgentEnd, Messages: *newMessages})
}

func streamAssistantResponse(ctx context.Context, currentContext *AgentContext, config AgentLoopConfig, emit AgentEventSink) (Message, error) {
	messages := currentContext.Messages
	if config.TransformContext != nil {
		transformed, err := config.TransformContext(messages, ctx)
		if err == nil {
			messages = transformed
		}
	}

	llmMessages := messages
	if config.ConvertToLlm != nil {
		converted, err := config.ConvertToLlm(messages)
		if err == nil {
			llmMessages = converted
		}
	}

	llmContext := LLMContext{
		SystemPrompt: currentContext.SystemPrompt,
		Messages:     llmMessages,
		Tools:        toolsToContextTools(currentContext.Tools),
	}

	streamFn := config.StreamFn
	if streamFn == nil {
		streamFn = GetDefaultStreamFn()
	}

	options := config.StreamOptions
	if options == nil {
		options = &StreamOptions{}
	}
	options = cloneStreamOptions(options)
	if config.GetAPIKey != nil {
		if key, err := config.GetAPIKey(config.Model.Provider); err == nil && key != "" {
			options.APIKey = key
		}
	}

	response, err := streamFn(ctx, config.Model, llmContext, options)
	if err != nil {
		return errorAssistantMessage(config.Model, err.Error(), StopReasonError), nil
	}

	var partialMessage *Message
	addedPartial := false

	for {
		event, ok := response.Next()
		if !ok {
			break
		}
		switch event.Type {
		case AssistantEventStart:
			pm := assistantMessageFromEvent(event.Message, config.Model)
			partialMessage = &pm
			currentContext.Messages = append(currentContext.Messages, pm)
			addedPartial = true
			if err := emit(AgentEvent{Type: EventMessageStart, MessageEvent: pm, AssistantEvent: &event}); err != nil {
				return Message{}, err
			}
		case AssistantEventTextStart, AssistantEventTextDelta, AssistantEventTextEnd,
			AssistantEventThinkingStart, AssistantEventThinkingDelta, AssistantEventThinkingEnd,
			AssistantEventToolCallStart, AssistantEventToolCallDelta, AssistantEventToolCallEnd:
			if partialMessage != nil {
				pm := assistantMessageFromEvent(event.Message, config.Model)
				partialMessage = &pm
				currentContext.Messages[len(currentContext.Messages)-1] = pm
				if err := emit(AgentEvent{Type: EventMessageUpdate, MessageEvent: pm, AssistantEvent: &event}); err != nil {
					return Message{}, err
				}
			}
		case AssistantEventDone, AssistantEventError:
			finalMessage := assistantMessageFromEvent(event.Message, config.Model)
			if addedPartial {
				currentContext.Messages[len(currentContext.Messages)-1] = finalMessage
			} else {
				currentContext.Messages = append(currentContext.Messages, finalMessage)
				if err := emit(AgentEvent{Type: EventMessageStart, MessageEvent: finalMessage, AssistantEvent: &event}); err != nil {
					return Message{}, err
				}
			}
			if err := emit(AgentEvent{Type: EventMessageEnd, MessageEvent: finalMessage, AssistantEvent: &event}); err != nil {
				return Message{}, err
			}
			return finalMessage, nil
		}
	}

	finalMessage := assistantMessageFromEvent(nil, config.Model)
	if addedPartial {
		currentContext.Messages[len(currentContext.Messages)-1] = finalMessage
	} else {
		currentContext.Messages = append(currentContext.Messages, finalMessage)
		if err := emit(AgentEvent{Type: EventMessageStart, MessageEvent: finalMessage}); err != nil {
			return Message{}, err
		}
	}
	if err := emit(AgentEvent{Type: EventMessageEnd, MessageEvent: finalMessage}); err != nil {
		return Message{}, err
	}
	return finalMessage, nil
}

func assistantMessageFromEvent(am *AssistantMessage, model Model) Message {
	if am == nil {
		usage := EmptyUsage()
		return Message{Role: RoleAssistant, Content: mustJSON([]ContentBlock{}), API: model.API, Provider: model.Provider, Model: model.ID, Usage: &usage, StopReason: StopReasonStop, Timestamp: nowMillis()}
	}
	usage := am.Usage
	return Message{
		Role: RoleAssistant, Content: mustJSON(am.Content), API: am.API, Provider: am.Provider, Model: am.Model,
		Usage: &usage, StopReason: am.StopReason, ErrorMessage: am.ErrorMessage, RawStopReason: am.RawStopReason,
		ResponseID: am.ResponseID, ResponseModel: am.ResponseModel, Timestamp: am.Timestamp,
	}
}

func errorAssistantMessage(model Model, message string, stop StopReason) Message {
	usage := EmptyUsage()
	return Message{
		Role: RoleAssistant, Content: mustJSON([]ContentBlock{}), API: model.API, Provider: model.Provider, Model: model.ID,
		Usage: &usage, StopReason: stop, ErrorMessage: message, Timestamp: nowMillis(),
	}
}

func toolsToContextTools(tools []AgentTool) []Tool {
	out := make([]Tool, 0, len(tools))
	for _, t := range tools {
		out = append(out, Tool{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	return out
}

func cloneStreamOptions(o *StreamOptions) *StreamOptions {
	if o == nil {
		return &StreamOptions{}
	}
	c := *o
	return &c
}

type executedToolCallBatch struct {
	messages  []Message
	terminate bool
}

func failToolCallsFromTruncatedMessage(toolCalls []ToolCall, emit AgentEventSink) executedToolCallBatch {
	var messages []Message
	for _, toolCall := range toolCalls {
		_ = emit(AgentEvent{Type: EventToolExecutionStart, ToolCallID: toolCall.ID, ToolName: toolCall.Name, Args: toolCall.Arguments})
		result := AgentToolResult{
			Content: []ContentBlock{TextBlock("Tool call \"" + toolCall.Name + "\" was not executed: the response hit the output token limit, so its arguments may be truncated. Re-issue the tool call with complete arguments.")},
			Details: map[string]any{},
		}
		finalized := finalizedToolCallOutcome{toolCall: toolCall, result: result, isError: true}
		emitToolExecutionEnd(finalized, emit)
		toolResultMessage := createToolResultMessage(finalized)
		emitToolResultMessage(toolResultMessage, emit)
		messages = append(messages, toolResultMessage)
	}
	return executedToolCallBatch{messages: messages, terminate: false}
}

func executeToolCalls(ctx context.Context, currentContext *AgentContext, assistantMessage Message, config AgentLoopConfig, emit AgentEventSink) executedToolCallBatch {
	var toolCalls []ToolCall
	var blocks []ContentBlock
	_ = json.Unmarshal(assistantMessage.Content, &blocks)
	for _, b := range blocks {
		if b.Type == ContentToolCall {
			toolCalls = append(toolCalls, ToolCall{Type: "toolCall", ID: b.ID, Name: b.Name, Arguments: b.Arguments})
		}
	}

	hasSequential := false
	for _, tc := range toolCalls {
		for _, t := range currentContext.Tools {
			if t.Name == tc.Name && t.ExecutionMode == ToolExecutionSequential {
				hasSequential = true
			}
		}
	}
	if config.ToolExecution == ToolExecutionSequential || hasSequential {
		return executeToolCallsSequential(ctx, currentContext, assistantMessage, toolCalls, config, emit)
	}
	return executeToolCallsParallel(ctx, currentContext, assistantMessage, toolCalls, config, emit)
}

type preparedToolCall struct {
	kind     string
	toolCall ToolCall
	tool     AgentTool
	args     map[string]any
	result   AgentToolResult
	isError  bool
}

type immediateToolCallOutcome struct {
	result  AgentToolResult
	isError bool
}

type executedToolCallOutcome struct {
	result  AgentToolResult
	isError bool
}

type finalizedToolCallOutcome struct {
	toolCall ToolCall
	result   AgentToolResult
	isError  bool
}

func executeToolCallsSequential(ctx context.Context, currentContext *AgentContext, assistantMessage Message, toolCalls []ToolCall, config AgentLoopConfig, emit AgentEventSink) executedToolCallBatch {
	var finalizedCalls []finalizedToolCallOutcome
	var messages []Message

	for _, toolCall := range toolCalls {
		_ = emit(AgentEvent{Type: EventToolExecutionStart, ToolCallID: toolCall.ID, ToolName: toolCall.Name, Args: toolCall.Arguments})

		preparation := prepareToolCall(ctx, currentContext, assistantMessage, toolCall, config)
		var finalized finalizedToolCallOutcome
		if preparation.kind == "immediate" {
			finalized = finalizedToolCallOutcome{toolCall: toolCall, result: preparation.result, isError: preparation.isError}
		} else {
			executed := executePreparedToolCall(ctx, preparation, emit)
			finalized = finalizeExecutedToolCall(currentContext, assistantMessage, preparation, executed, config)
		}

		emitToolExecutionEnd(finalized, emit)
		toolResultMessage := createToolResultMessage(finalized)
		emitToolResultMessage(toolResultMessage, emit)
		finalizedCalls = append(finalizedCalls, finalized)
		messages = append(messages, toolResultMessage)

		if ctx.Err() != nil {
			break
		}
	}

	return executedToolCallBatch{messages: messages, terminate: shouldTerminateToolBatch(finalizedCalls)}
}

func executeToolCallsParallel(ctx context.Context, currentContext *AgentContext, assistantMessage Message, toolCalls []ToolCall, config AgentLoopConfig, emit AgentEventSink) executedToolCallBatch {
	type entry struct {
		immediate *finalizedToolCallOutcome
		run       func() finalizedToolCallOutcome
	}
	var entries []entry

	for _, toolCall := range toolCalls {
		_ = emit(AgentEvent{Type: EventToolExecutionStart, ToolCallID: toolCall.ID, ToolName: toolCall.Name, Args: toolCall.Arguments})

		preparation := prepareToolCall(ctx, currentContext, assistantMessage, toolCall, config)
		if preparation.kind == "immediate" {
			finalized := finalizedToolCallOutcome{toolCall: toolCall, result: preparation.result, isError: preparation.isError}
			emitToolExecutionEnd(finalized, emit)
			entries = append(entries, entry{immediate: &finalized})
			if ctx.Err() != nil {
				break
			}
			continue
		}

		prep := preparation
		entries = append(entries, entry{run: func() finalizedToolCallOutcome {
			executed := executePreparedToolCall(ctx, prep, emit)
			finalized := finalizeExecutedToolCall(currentContext, assistantMessage, prep, executed, config)
			emitToolExecutionEnd(finalized, emit)
			return finalized
		}})
		if ctx.Err() != nil {
			break
		}
	}

	ordered := make([]finalizedToolCallOutcome, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		if e.immediate != nil {
			ordered[i] = *e.immediate
			continue
		}
		wg.Add(1)
		go func(i int, e entry) {
			defer wg.Done()
			ordered[i] = e.run()
		}(i, e)
	}
	wg.Wait()

	var messages []Message
	for _, finalized := range ordered {
		toolResultMessage := createToolResultMessage(finalized)
		emitToolResultMessage(toolResultMessage, emit)
		messages = append(messages, toolResultMessage)
	}

	return executedToolCallBatch{messages: messages, terminate: shouldTerminateToolBatch(ordered)}
}

func shouldTerminateToolBatch(finalizedCalls []finalizedToolCallOutcome) bool {
	if len(finalizedCalls) == 0 {
		return false
	}
	for _, f := range finalizedCalls {
		if !f.result.Terminate {
			return false
		}
	}
	return true
}

func prepareToolCall(ctx context.Context, currentContext *AgentContext, assistantMessage Message, toolCall ToolCall, config AgentLoopConfig) *preparedToolCall {
	var tool *AgentTool
	for i := range currentContext.Tools {
		if currentContext.Tools[i].Name == toolCall.Name {
			tool = &currentContext.Tools[i]
			break
		}
	}
	if tool == nil {
		return &preparedToolCall{kind: "immediate", result: errorToolResult("Tool " + toolCall.Name + " not found"), isError: true}
	}

	args := toolCall.Arguments
	if tool.PrepareArgs != nil {
		args = tool.PrepareArgs(args)
	}
	validatedArgs, err := validateToolArguments(*tool, args)
	if err != nil {
		return &preparedToolCall{kind: "immediate", result: errorToolResult(err.Error()), isError: true}
	}

	if config.BeforeToolCall != nil {
		beforeResult, berr := config.BeforeToolCall(BeforeToolCallContext{
			AssistantMessage: assistantMessage, ToolCall: toolCall, Args: validatedArgs, Context: currentContext,
		}, ctx)
		if berr == nil && beforeResult != nil && beforeResult.Block {
			result := errorToolResult(beforeResult.Reason)
			if beforeResult.Reason == "" {
				result = errorToolResult("Tool execution was blocked")
			}
			if beforeResult.Terminate {
				result.Terminate = true
			}
			return &preparedToolCall{kind: "immediate", result: result, isError: true}
		}
	}

	if ctx.Err() != nil {
		return &preparedToolCall{kind: "immediate", result: errorToolResult("Operation aborted"), isError: true}
	}

	return &preparedToolCall{kind: "prepared", toolCall: toolCall, tool: *tool, args: validatedArgs}
}

func executePreparedToolCall(ctx context.Context, prepared *preparedToolCall, emit AgentEventSink) executedToolCallOutcome {
	var updateEvents []func()
	acceptingUpdates := true

	result, err := prepared.tool.Execute(ctx, prepared.toolCall.ID, prepared.args, func(partial AgentToolResult) {
		if !acceptingUpdates {
			return
		}
		updateEvents = append(updateEvents, func() {
			_ = emit(AgentEvent{Type: EventToolExecutionUpdate, ToolCallID: prepared.toolCall.ID, ToolName: prepared.toolCall.Name, Args: prepared.toolCall.Arguments, PartialResult: partial})
		})
	})
	acceptingUpdates = false
	for _, f := range updateEvents {
		f()
	}
	if err != nil {
		return executedToolCallOutcome{result: errorToolResult(err.Error()), isError: true}
	}
	return executedToolCallOutcome{result: result, isError: false}
}

func finalizeExecutedToolCall(currentContext *AgentContext, assistantMessage Message, prepared *preparedToolCall, executed executedToolCallOutcome, config AgentLoopConfig) finalizedToolCallOutcome {
	result := executed.result
	isError := executed.isError

	if config.AfterToolCall != nil {
		afterResult, aerr := config.AfterToolCall(AfterToolCallContext{
			AssistantMessage: assistantMessage, ToolCall: prepared.toolCall, Args: prepared.args,
			Result: result, IsError: isError, Context: currentContext,
		}, context.Background())
		if aerr != nil {
			result = errorToolResult(aerr.Error())
			isError = true
		} else if afterResult != nil {
			if afterResult.Content != nil {
				result.Content = afterResult.Content
			}
			if afterResult.Details != nil {
				result.Details = afterResult.Details
			}
			if afterResult.Usage != nil {
				result.Usage = afterResult.Usage
			}
			if afterResult.Terminate != nil {
				result.Terminate = *afterResult.Terminate
			}
			if afterResult.IsError != nil {
				isError = *afterResult.IsError
			}
		}
	}

	return finalizedToolCallOutcome{toolCall: prepared.toolCall, result: result, isError: isError}
}

func errorToolResult(message string) AgentToolResult {
	return AgentToolResult{
		Content: []ContentBlock{TextBlock(message)},
		Details: map[string]any{},
	}
}

func emitToolExecutionEnd(finalized finalizedToolCallOutcome, emit AgentEventSink) {
	_ = emit(AgentEvent{Type: EventToolExecutionEnd, ToolCallID: finalized.toolCall.ID, ToolName: finalized.toolCall.Name, Result: finalized.result, IsError: finalized.isError})
}

func createToolResultMessage(finalized finalizedToolCallOutcome) Message {
	content := finalized.result.Content
	if content == nil {
		content = []ContentBlock{}
	}
	msg := Message{
		Role: RoleToolResult, ToolCallID: finalized.toolCall.ID, ToolName: finalized.toolCall.Name,
		Content: mustJSON(content), IsError: finalized.isError, Timestamp: nowMillis(),
	}
	if finalized.result.Usage != nil {
		msg.Usage = finalized.result.Usage
	}
	if len(finalized.result.AddedToolNames) > 0 {
		msg.AddedToolNames = finalized.result.AddedToolNames
	}
	return msg
}

func emitToolResultMessage(toolResultMessage Message, emit AgentEventSink) {
	_ = emit(AgentEvent{Type: EventMessageStart, MessageEvent: toolResultMessage})
	_ = emit(AgentEvent{Type: EventMessageEnd, MessageEvent: toolResultMessage})
}
