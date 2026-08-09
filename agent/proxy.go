package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ProxyStreamOptions are options for the proxy stream function.
type ProxyStreamOptions struct {
	// AuthToken is the auth token for the proxy server.
	AuthToken string
	// ProxyURL is the proxy server URL (e.g. "https://genai.example.com").
	ProxyURL string
	// Signal is the local abort context for the proxy request.
	Signal context.Context
	// StreamOptions are forwarded to the proxy request.
	StreamOptions *StreamOptions
}

// ProxyAssistantMessageEvent is a proxy event type with the partial field
// stripped to reduce bandwidth.
type ProxyAssistantMessageEvent struct {
	Type             string     `json:"type"`
	ContentIndex     int        `json:"contentIndex,omitempty"`
	Delta            string     `json:"delta,omitempty"`
	ContentSignature string     `json:"contentSignature,omitempty"`
	ID               string     `json:"id,omitempty"`
	ToolName         string     `json:"toolName,omitempty"`
	ToolCall         *ToolCall  `json:"toolCall,omitempty"`
	Reason           StopReason `json:"reason,omitempty"`
	ErrorMessage     string     `json:"errorMessage,omitempty"`
	Usage            *Usage     `json:"usage,omitempty"`
}

// StreamProxy returns a stream function that proxies through a server instead
// of calling LLM providers directly. The server strips the partial field from
// delta events to reduce bandwidth; the partial message is reconstructed
// client-side.
func StreamProxy(model Model, llmContext LLMContext, options ProxyStreamOptions) *AssistantMessageEventStream {
	stream := NewAssistantMessageEventStream()

	go func() {
		partial := &AssistantMessage{
			Role:       "assistant",
			StopReason: StopReasonPending,
			Content:    []ContentBlock{},
			API:        model.API,
			Provider:   model.Provider,
			Model:      model.ID,
			Usage:      EmptyUsage(),
			Timestamp:  nowMillis(),
		}

		reqCtx := context.Background()
		if options.Signal != nil {
			reqCtx = options.Signal
		}

		body, err := json.Marshal(map[string]any{
			"model":   model,
			"context": llmContext,
			"options": options.StreamOptions,
		})
		if err != nil {
			partial.StopReason = StopReasonError
			partial.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: partial})
			stream.End(nil)
			return
		}

		url := strings.TrimSuffix(options.ProxyURL, "/") + "/api/stream"
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			partial.StopReason = StopReasonError
			partial.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: partial})
			stream.End(nil)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+options.AuthToken)

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			partial.StopReason = StopReasonError
			if reqCtx.Err() != nil {
				partial.StopReason = StopReasonAborted
			}
			partial.ErrorMessage = err.Error()
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: partial.StopReason, Error: partial})
			stream.End(nil)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			partial.StopReason = StopReasonError
			partial.ErrorMessage = fmt.Sprintf("Proxy error: %d %s", resp.StatusCode, resp.Status)
			stream.Push(AssistantMessageEvent{Type: AssistantEventError, Reason: StopReasonError, Error: partial})
			stream.End(nil)
			return
		}

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			if data == "" {
				continue
			}
			var proxyEvent ProxyAssistantMessageEvent
			if err := json.Unmarshal([]byte(data), &proxyEvent); err != nil {
				continue
			}
			if event := processProxyEvent(proxyEvent, partial); event != nil {
				stream.Push(*event)
			}
		}

		stream.End(nil)
	}()

	return stream
}

func processProxyEvent(proxyEvent ProxyAssistantMessageEvent, partial *AssistantMessage) *AssistantMessageEvent {
	switch proxyEvent.Type {
	case "start":
		return &AssistantMessageEvent{Type: AssistantEventStart, Message: partial}
	case "text_start":
		ensureContentIndex(partial, proxyEvent.ContentIndex, TextBlock(""))
		return &AssistantMessageEvent{Type: AssistantEventTextStart, ContentIndex: proxyEvent.ContentIndex, Message: partial}
	case "text_delta":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentText {
			partial.Content[proxyEvent.ContentIndex].Text += proxyEvent.Delta
			return &AssistantMessageEvent{Type: AssistantEventTextDelta, ContentIndex: proxyEvent.ContentIndex, Delta: proxyEvent.Delta, Message: partial}
		}
	case "text_end":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentText {
			partial.Content[proxyEvent.ContentIndex].TextSignature = proxyEvent.ContentSignature
			return &AssistantMessageEvent{Type: AssistantEventTextEnd, ContentIndex: proxyEvent.ContentIndex, Content: partial.Content[proxyEvent.ContentIndex].Text, Message: partial}
		}
	case "thinking_start":
		ensureContentIndex(partial, proxyEvent.ContentIndex, ThinkingBlock(""))
		return &AssistantMessageEvent{Type: AssistantEventThinkingStart, ContentIndex: proxyEvent.ContentIndex, Message: partial}
	case "thinking_delta":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentThinking {
			partial.Content[proxyEvent.ContentIndex].Thinking += proxyEvent.Delta
			return &AssistantMessageEvent{Type: AssistantEventThinkingDelta, ContentIndex: proxyEvent.ContentIndex, Delta: proxyEvent.Delta, Message: partial}
		}
	case "thinking_end":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentThinking {
			partial.Content[proxyEvent.ContentIndex].ThinkingSignature = proxyEvent.ContentSignature
			return &AssistantMessageEvent{Type: AssistantEventThinkingEnd, ContentIndex: proxyEvent.ContentIndex, Content: partial.Content[proxyEvent.ContentIndex].Thinking, Message: partial}
		}
	case "toolcall_start":
		block := ToolCallBlock(proxyEvent.ID, proxyEvent.ToolName, map[string]any{})
		ensureContentIndex(partial, proxyEvent.ContentIndex, block)
		return &AssistantMessageEvent{Type: AssistantEventToolCallStart, ContentIndex: proxyEvent.ContentIndex, ToolCall: &ToolCall{Type: "toolCall", ID: proxyEvent.ID, Name: proxyEvent.ToolName, Arguments: map[string]any{}}, Message: partial}
	case "toolcall_delta":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentToolCall {
			partial.Content[proxyEvent.ContentIndex].Arguments = parseStreamingJSON(proxyEvent.Delta)
			return &AssistantMessageEvent{Type: AssistantEventToolCallDelta, ContentIndex: proxyEvent.ContentIndex, Delta: proxyEvent.Delta, Message: partial}
		}
	case "toolcall_end":
		if proxyEvent.ContentIndex < len(partial.Content) && partial.Content[proxyEvent.ContentIndex].Type == ContentToolCall {
			if proxyEvent.ToolCall != nil {
				partial.Content[proxyEvent.ContentIndex].ID = proxyEvent.ToolCall.ID
				partial.Content[proxyEvent.ContentIndex].Name = proxyEvent.ToolCall.Name
				partial.Content[proxyEvent.ContentIndex].Arguments = proxyEvent.ToolCall.Arguments
			}
			return &AssistantMessageEvent{Type: AssistantEventToolCallEnd, ContentIndex: proxyEvent.ContentIndex, ToolCall: &ToolCall{Type: "toolCall", ID: partial.Content[proxyEvent.ContentIndex].ID, Name: partial.Content[proxyEvent.ContentIndex].Name, Arguments: partial.Content[proxyEvent.ContentIndex].Arguments}, Message: partial}
		}
	case "done":
		partial.StopReason = proxyEvent.Reason
		if proxyEvent.Usage != nil {
			partial.Usage = *proxyEvent.Usage
		}
		return &AssistantMessageEvent{Type: AssistantEventDone, Reason: proxyEvent.Reason, Message: partial}
	case "error":
		partial.StopReason = proxyEvent.Reason
		partial.ErrorMessage = proxyEvent.ErrorMessage
		if proxyEvent.Usage != nil {
			partial.Usage = *proxyEvent.Usage
		}
		return &AssistantMessageEvent{Type: AssistantEventError, Reason: proxyEvent.Reason, Error: partial}
	}
	return nil
}

func ensureContentIndex(partial *AssistantMessage, index int, block ContentBlock) {
	for len(partial.Content) <= index {
		partial.Content = append(partial.Content, ContentBlock{})
	}
	partial.Content[index] = block
}
