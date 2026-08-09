package agent

import (
	"context"
	"sync"
)

var (
	defaultStreamFnMu sync.RWMutex
	defaultStreamFn   StreamFn
)

// SetDefaultStreamFn configures the fallback stream function used when callers
// omit streamFn.
func SetDefaultStreamFn(fn StreamFn) {
	defaultStreamFnMu.Lock()
	defer defaultStreamFnMu.Unlock()
	defaultStreamFn = fn
}

// GetDefaultStreamFn returns the configured default stream function.
func GetDefaultStreamFn() StreamFn {
	defaultStreamFnMu.RLock()
	defer defaultStreamFnMu.RUnlock()
	if defaultStreamFn == nil {
		panic("No default stream function configured. Pass streamFn explicitly or call SetDefaultStreamFn().")
	}
	return defaultStreamFn
}

// OpenAIChatCompletionsStreamFn returns a StreamFn that calls an
// OpenAI-compatible chat completions endpoint.
func OpenAIChatCompletionsStreamFn() StreamFn {
	return func(ctx context.Context, model Model, context LLMContext, options *StreamOptions) (*AssistantMessageEventStream, error) {
		return openAICompletionsStream(ctx, model, context, options)
	}
}

// DefaultStreamFn returns a stream function that dispatches to the OpenAI
// completions provider. It is the default used by the Agent when no streamFn
// is provided.
func DefaultStreamFn() StreamFn {
	return OpenAIChatCompletionsStreamFn()
}
