package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// openAICompletionsStream implements an OpenAI-compatible chat completions
// stream function. It mirrors the behavior of the pi-ai openai-completions
// provider for the subset of features the agent loop needs.
func openAICompletionsStream(ctx context.Context, model Model, context LLMContext, options *StreamOptions) (*AssistantMessageEventStream, error) {
	stream := NewAssistantMessageEventStream()

	go func() {
		output := &AssistantMessage{
			Role:       "assistant",
			Content:    []ContentBlock{},
			API:        model.API,
			Provider:   model.Provider,
			Model:      model.ID,
			Usage:      EmptyUsage(),
			StopReason: StopReasonPending,
			Timestamp:  nowMillis(),
		}

		params, err := buildCompletionsParams(model, context, options)
		if err != nil {
			output.StopReason = StopReasonError
			output.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: output})
			stream.End(nil)
			return
		}

		if options != nil && options.OnPayload != nil {
			next, perr := options.OnPayload(params, model)
			if perr == nil && next != nil {
				params = next
			}
		}

		body, err := json.Marshal(params)
		if err != nil {
			output.StopReason = StopReasonError
			output.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: output})
			stream.End(nil)
			return
		}

		reqCtx := ctx
		if options != nil && options.Signal != nil {
			reqCtx = options.Signal
		}

		baseURL := strings.TrimSuffix(model.BaseURL, "/")
		url := baseURL + "/chat/completions"
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			output.StopReason = StopReasonError
			output.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: output})
			stream.End(nil)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		apiKey := ""
		if options != nil {
			apiKey = options.APIKey
		}
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		for k, v := range model.Headers {
			req.Header.Set(k, v)
		}
		if options != nil {
			for k, v := range options.Headers {
				req.Header.Set(k, v)
			}
		}

		client := &http.Client{}
		if options != nil && options.TimeoutMs != nil {
			client.Timeout = time.Duration(*options.TimeoutMs) * time.Millisecond
		}
		resp, err := client.Do(req)
		if err != nil {
			output.StopReason = StopReasonAborted
			if reqCtx.Err() == nil {
				output.StopReason = StopReasonError
			}
			output.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: output.StopReason, Error: output})
			stream.End(nil)
			return
		}
		defer resp.Body.Close()

		if options != nil && options.OnResponse != nil {
			headers := map[string]string{}
			for k, v := range resp.Header {
				if len(v) > 0 {
					headers[k] = v[0]
				}
			}
			_ = options.OnResponse(resp.StatusCode, headers, model)
		}

		if resp.StatusCode != http.StatusOK {
			bodyBytes, _ := io.ReadAll(resp.Body)
			output.StopReason = StopReasonError
			output.ErrorMessage = fmt.Sprintf("Provider returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: output})
			stream.End(nil)
			return
		}

		stream.Push(AssistantMessageEvent{Type: AssistantEventStart, Message: output})

		textBlock := -1
		thinkingBlock := -1
		toolCallBlocks := map[int]*ToolCall{}
		toolCallArgs := map[int]string{}
		hasFinishReason := false

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}

			var chunk struct {
				ID      string      `json:"id"`
				Model   string      `json:"model"`
				Usage   *chunkUsage `json:"usage"`
				Choices []struct {
					FinishReason *string `json:"finish_reason"`
					Delta        struct {
						Content          *string `json:"content"`
						ReasoningContent *string `json:"reasoning_content"`
						Reasoning        *string `json:"reasoning"`
						ReasoningText    *string `json:"reasoning_text"`
						ToolCalls        []struct {
							Index    *int   `json:"index"`
							ID       string `json:"id"`
							Function *struct {
								Name      string `json:"name"`
								Arguments string `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"delta"`
				} `json:"choices"`
			}
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				continue
			}

			if chunk.ID != "" && output.ResponseID == "" {
				output.ResponseID = chunk.ID
			}
			if chunk.Model != "" && chunk.Model != model.ID && output.ResponseModel == "" {
				output.ResponseModel = chunk.Model
			}
			if chunk.Usage != nil {
				output.Usage = parseChunkUsage(chunk.Usage, model)
			}

			if len(chunk.Choices) == 0 {
				continue
			}
			choice := chunk.Choices[0]

			if choice.FinishReason != nil {
				output.RawStopReason = *choice.FinishReason
				output.StopReason = mapStopReason(*choice.FinishReason)
				hasFinishReason = true
			}

			delta := choice.Delta
			if delta.Content != nil && *delta.Content != "" {
				if textBlock == -1 {
					output.Content = append(output.Content, TextBlock(""))
					textBlock = len(output.Content) - 1
					stream.Push(AssistantMessageEvent{Type: AssistantEventTextStart, ContentIndex: textBlock, Message: output})
				}
				output.Content[textBlock].Text += *delta.Content
				stream.Push(AssistantMessageEvent{Type: AssistantEventTextDelta, ContentIndex: textBlock, Delta: *delta.Content, Message: output})
			}

			reasoningDelta := ""
			if delta.ReasoningContent != nil {
				reasoningDelta = *delta.ReasoningContent
			} else if delta.Reasoning != nil {
				reasoningDelta = *delta.Reasoning
			} else if delta.ReasoningText != nil {
				reasoningDelta = *delta.ReasoningText
			}
			if reasoningDelta != "" {
				if thinkingBlock == -1 {
					output.Content = append(output.Content, ThinkingBlock(""))
					thinkingBlock = len(output.Content) - 1
					stream.Push(AssistantMessageEvent{Type: AssistantEventThinkingStart, ContentIndex: thinkingBlock, Message: output})
				}
				output.Content[thinkingBlock].Thinking += reasoningDelta
				stream.Push(AssistantMessageEvent{Type: AssistantEventThinkingDelta, ContentIndex: thinkingBlock, Delta: reasoningDelta, Message: output})
			}

			for _, tc := range delta.ToolCalls {
				idx := 0
				if tc.Index != nil {
					idx = *tc.Index
				}
				block, ok := toolCallBlocks[idx]
				if !ok {
					block = &ToolCall{Type: "toolCall", ID: tc.ID, Arguments: map[string]any{}}
					toolCallBlocks[idx] = block
					output.Content = append(output.Content, ContentBlock{Type: ContentToolCall, ID: tc.ID, Name: tc.Function.Name, Arguments: map[string]any{}})
					ci := len(output.Content) - 1
					stream.Push(AssistantMessageEvent{Type: AssistantEventToolCallStart, ContentIndex: ci, ToolCall: block, Message: output})
				}
				if tc.ID != "" && block.ID == "" {
					block.ID = tc.ID
					output.Content[len(output.Content)-1].ID = tc.ID
				}
				if tc.Function != nil {
					if tc.Function.Name != "" && block.Name == "" {
						block.Name = tc.Function.Name
						output.Content[len(output.Content)-1].Name = tc.Function.Name
					}
					if tc.Function.Arguments != "" {
						toolCallArgs[idx] += tc.Function.Arguments
						block.Arguments = parseStreamingJSON(toolCallArgs[idx])
						output.Content[len(output.Content)-1].Arguments = block.Arguments
						stream.Push(AssistantMessageEvent{Type: AssistantEventToolCallDelta, ContentIndex: len(output.Content) - 1, Delta: tc.Function.Arguments, ToolCall: block, Message: output})
					}
				}
			}
		}

		// Finalize blocks
		for i := range output.Content {
			switch output.Content[i].Type {
			case ContentText:
				stream.Push(AssistantMessageEvent{Type: AssistantEventTextEnd, ContentIndex: i, Content: output.Content[i].Text, Message: output})
			case ContentThinking:
				stream.Push(AssistantMessageEvent{Type: AssistantEventThinkingEnd, ContentIndex: i, Content: output.Content[i].Thinking, Message: output})
			case ContentToolCall:
				stream.Push(AssistantMessageEvent{Type: AssistantEventToolCallEnd, ContentIndex: i, ToolCall: &ToolCall{Type: "toolCall", ID: output.Content[i].ID, Name: output.Content[i].Name, Arguments: output.Content[i].Arguments}, Message: output})
			}
		}

		if reqCtx.Err() != nil {
			output.StopReason = StopReasonAborted
			output.ErrorMessage = "Request was aborted"
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonAborted, Error: output})
			stream.End(nil)
			return
		}

		if !hasFinishReason {
			hasToolCall := false
			for _, c := range output.Content {
				if c.Type == ContentToolCall {
					hasToolCall = true
					break
				}
			}
			if hasToolCall {
				output.StopReason = StopReasonToolUse
			} else {
				output.StopReason = StopReasonStop
			}
		}

		if output.StopReason == StopReasonError {
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: output})
			stream.End(nil)
			return
		}

		stream.Push(AssistantMessageEvent{Type: AssistantEventDone, Reason: output.StopReason, Message: output})
		stream.End(nil)
	}()

	return stream, nil
}

func buildCompletionsParams(model Model, context LLMContext, options *StreamOptions) (map[string]any, error) {
	messages, err := convertMessages(model, context)
	if err != nil {
		return nil, err
	}
	params := map[string]any{
		"model":    model.ID,
		"messages": messages,
		"stream":   true,
	}
	if options != nil {
		if options.MaxTokens != nil {
			params["max_tokens"] = *options.MaxTokens
		}
		if options.Temperature != nil {
			params["temperature"] = *options.Temperature
		}
		if options.Reasoning != nil && *options.Reasoning != ThinkingOff && model.Reasoning {
			params["thinking"] = map[string]any{"type": "enabled"}
		}
	}
	if len(context.Tools) > 0 {
		tools := make([]map[string]any, 0, len(context.Tools))
		for _, t := range context.Tools {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		params["tools"] = tools
	}
	return params, nil
}

func convertMessages(model Model, context LLMContext) ([]map[string]any, error) {
	var out []map[string]any
	if context.SystemPrompt != "" {
		out = append(out, map[string]any{"role": "system", "content": context.SystemPrompt})
	}
	for _, msg := range context.Messages {
		switch msg.Role {
		case RoleUser:
			out = append(out, map[string]any{"role": "user", "content": string(msg.Content)})
		case RoleAssistant:
			am := map[string]any{"role": "assistant"}
			content, toolCalls, err := decodeAssistantContent(msg.Content)
			if err != nil {
				return nil, err
			}
			if content != "" {
				am["content"] = content
			}
			if len(toolCalls) > 0 {
				am["tool_calls"] = toolCalls
			}
			if model.Reasoning {
				am["reasoning_content"] = ""
			}
			out = append(out, am)
		case RoleToolResult:
			text := decodeToolResultText(msg.Content)
			tm := map[string]any{"role": "tool", "content": text, "tool_call_id": msg.ToolCallID}
			out = append(out, tm)
		}
	}
	return out, nil
}

func decodeAssistantContent(raw json.RawMessage) (string, []map[string]any, error) {
	var blocks []ContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", nil, err
	}
	var text strings.Builder
	var toolCalls []map[string]any
	for _, b := range blocks {
		switch b.Type {
		case ContentText:
			text.WriteString(b.Text)
		case ContentToolCall:
			args, _ := json.Marshal(b.Arguments)
			toolCalls = append(toolCalls, map[string]any{
				"id":   b.ID,
				"type": "function",
				"function": map[string]any{
					"name":      b.Name,
					"arguments": string(args),
				},
			})
		}
	}
	return text.String(), toolCalls, nil
}

func decodeToolResultText(raw json.RawMessage) string {
	var blocks []ContentBlock
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var sb strings.Builder
		for _, b := range blocks {
			if b.Type == ContentText {
				sb.WriteString(b.Text)
			}
		}
		if sb.Len() > 0 {
			return sb.String()
		}
	}
	return "(no tool output)"
}

func parseStreamingJSON(accumulated string) map[string]any {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(accumulated), &parsed); err == nil {
		return parsed
	}
	return map[string]any{}
}

func parseChunkUsage(u *chunkUsage, model Model) Usage {
	promptTokens := u.PromptTokens
	cacheRead := 0
	cacheWrite := 0
	if u.PromptTokensDetails != nil {
		cacheRead = u.PromptTokensDetails.CachedTokens
		cacheWrite = u.PromptTokensDetails.CacheWriteTokens
	}
	input := promptTokens - cacheRead - cacheWrite
	if input < 0 {
		input = 0
	}
	output := u.CompletionTokens
	reasoning := 0
	if u.CompletionTokensDetails != nil {
		reasoning = u.CompletionTokensDetails.ReasoningTokens
	}
	return Usage{
		Input:       input,
		Output:      output,
		CacheRead:   cacheRead,
		CacheWrite:  cacheWrite,
		Reasoning:   reasoning,
		TotalTokens: input + output + cacheRead + cacheWrite,
		Cost:        Cost{},
	}
}

type chunkUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionTokensDetails *struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func mapStopReason(reason string) StopReason {
	switch reason {
	case "stop", "end":
		return StopReasonStop
	case "length":
		return StopReasonLength
	case "function_call", "tool_calls":
		return StopReasonToolUse
	case "content_filter":
		return StopReasonError
	case "network_error":
		return StopReasonError
	default:
		return StopReasonError
	}
}
