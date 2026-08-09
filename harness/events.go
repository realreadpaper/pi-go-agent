package harness

import "sync"

// RunStartEvent is emitted when a run starts.
type RunStartEvent struct {
	Type  string `json:"type"`
	Lane  string `json:"lane"`
	RunID string `json:"runId"`
}

// RunEndEvent is emitted when a run ends.
type RunEndEvent struct {
	Type    string `json:"type"`
	Lane    string `json:"lane"`
	RunID   string `json:"runId"`
	Outcome string `json:"outcome"`
	LeafID  string `json:"leafId"`
}

// HarnessEvent is a union of harness events.
type HarnessEvent struct {
	Type    string `json:"type"`
	Lane    string `json:"lane"`
	RunID   string `json:"runId"`
	Outcome string `json:"outcome"`
	LeafID  string `json:"leafId"`
}

// HarnessEventType constants.
const (
	HarnessEventRunStart = "run_start"
	HarnessEventRunEnd   = "run_end"
)

// HarnessEventListener receives harness events.
type HarnessEventListener func(event HarnessEvent)

// Events is the harness event registry.
type Events interface {
	On(eventType string, listener HarnessEventListener) func()
}

// WatchHandle is a watch handle.
type WatchHandle[TSnapshot any] struct {
	Snapshot    TSnapshot
	Start       func(listener HarnessEventListener)
	Unsubscribe func()
}

// HarnessEventBus is a thread-safe event bus.
type HarnessEventBus struct {
	mu             sync.Mutex
	listeners      map[string][]*eventEntry
	watchListeners []*eventEntry
}

type eventEntry struct {
	fn HarnessEventListener
}

// NewHarnessEventBus creates an event bus.
func NewHarnessEventBus() *HarnessEventBus {
	return &HarnessEventBus{listeners: map[string][]*eventEntry{}}
}

// On registers a listener for a type.
func (b *HarnessEventBus) On(eventType string, listener HarnessEventListener) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := &eventEntry{fn: listener}
	b.listeners[eventType] = append(b.listeners[eventType], entry)
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		listeners := b.listeners[eventType]
		for i, e := range listeners {
			if e == entry {
				b.listeners[eventType] = append(listeners[:i], listeners[i+1:]...)
				break
			}
		}
	}
}

// Emit publishes an event.
func (b *HarnessEventBus) Emit(event HarnessEvent) {
	b.mu.Lock()
	listeners := append([]*eventEntry{}, b.listeners[event.Type]...)
	watchers := append([]*eventEntry{}, b.watchListeners...)
	b.mu.Unlock()
	for _, e := range listeners {
		e.fn(event)
	}
	for _, e := range watchers {
		e.fn(event)
	}
}

// Watch returns a watch handle.
func (b *HarnessEventBus) Watch(captureSnapshot func() any) WatchHandle[any] {
	var listener HarnessEventListener
	var buffered []HarnessEvent
	receive := &eventEntry{fn: func(event HarnessEvent) {
		if listener != nil {
			listener(event)
		} else {
			buffered = append(buffered, event)
		}
	}}
	b.mu.Lock()
	b.watchListeners = append(b.watchListeners, receive)
	b.mu.Unlock()
	snapshot := captureSnapshot()

	return WatchHandle[any]{
		Snapshot: snapshot,
		Start: func(nextListener HarnessEventListener) {
			for len(buffered) > 0 {
				pending := buffered
				buffered = nil
				for _, event := range pending {
					nextListener(event)
				}
			}
			listener = nextListener
		},
		Unsubscribe: func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			for i, e := range b.watchListeners {
				if e == receive {
					b.watchListeners = append(b.watchListeners[:i], b.watchListeners[i+1:]...)
					break
				}
			}
			buffered = nil
		},
	}
}
