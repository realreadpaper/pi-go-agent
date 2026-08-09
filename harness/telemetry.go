package harness

import (
	"sync"
	"time"
)

// TelemetryAttributeValue is a telemetry attribute value.
type TelemetryAttributeValue = any

// TelemetrySpan is a telemetry span.
type TelemetrySpan struct {
	Name       string
	StartTime  time.Time
	EndTime    time.Time
	Attributes map[string]any
	Status     string
	Events     []TelemetrySpanEvent
}

// TelemetrySpanEvent is an event on a span.
type TelemetrySpanEvent struct {
	Name       string
	Timestamp  time.Time
	Attributes map[string]any
}

// TelemetryContext is the telemetry context.
type TelemetryContext interface {
	StartSpan(name string, attributes map[string]any) *TelemetrySpan
	EndSpan(span *TelemetrySpan, attributes map[string]any, status string)
	RecordEvent(span *TelemetrySpan, name string, attributes map[string]any)
}

// NoopTelemetryContext is a no-op telemetry context.
type NoopTelemetryContext struct{}

// StartSpan starts a span.
func (NoopTelemetryContext) StartSpan(name string, attributes map[string]any) *TelemetrySpan {
	return &TelemetrySpan{Name: name, StartTime: time.Now(), Attributes: map[string]any{}}
}

// EndSpan ends a span.
func (NoopTelemetryContext) EndSpan(span *TelemetrySpan, attributes map[string]any, status string) {}

// RecordEvent records an event.
func (NoopTelemetryContext) RecordEvent(span *TelemetrySpan, name string, attributes map[string]any) {
}

// InMemoryTelemetryContext records spans in memory.
type InMemoryTelemetryContext struct {
	mu    sync.Mutex
	spans []*TelemetrySpan
}

// NewInMemoryTelemetryContext creates an in-memory telemetry context.
func NewInMemoryTelemetryContext() *InMemoryTelemetryContext {
	return &InMemoryTelemetryContext{}
}

// StartSpan starts a span.
func (c *InMemoryTelemetryContext) StartSpan(name string, attributes map[string]any) *TelemetrySpan {
	return &TelemetrySpan{Name: name, StartTime: time.Now(), Attributes: cloneAttrs(attributes)}
}

// EndSpan ends a span.
func (c *InMemoryTelemetryContext) EndSpan(span *TelemetrySpan, attributes map[string]any, status string) {
	span.EndTime = time.Now()
	span.Status = status
	for k, v := range attributes {
		span.Attributes[k] = v
	}
	c.mu.Lock()
	c.spans = append(c.spans, span)
	c.mu.Unlock()
}

// RecordEvent records an event.
func (c *InMemoryTelemetryContext) RecordEvent(span *TelemetrySpan, name string, attributes map[string]any) {
	span.Events = append(span.Events, TelemetrySpanEvent{Name: name, Timestamp: time.Now(), Attributes: cloneAttrs(attributes)})
}

// Spans returns recorded spans.
func (c *InMemoryTelemetryContext) Spans() []*TelemetrySpan {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*TelemetrySpan{}, c.spans...)
}

func cloneAttrs(attrs map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range attrs {
		out[k] = v
	}
	return out
}

// StartAiSpan starts an AI request span.
func StartAiSpan(ctx TelemetryContext, operation, provider, model, api string, streaming bool) *TelemetrySpan {
	return ctx.StartSpan("pi.ai.request", map[string]any{
		"pi.ai.operation": operation,
		"pi.ai.provider":  provider,
		"pi.ai.model":     model,
		"pi.ai.api":       api,
		"pi.ai.streaming": streaming,
	})
}

// StartHarnessSpan starts a harness span.
func StartHarnessSpan(ctx TelemetryContext, name string, attributes map[string]any) *TelemetrySpan {
	return ctx.StartSpan(name, attributes)
}
