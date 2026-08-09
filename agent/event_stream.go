package agent

import "sync"

// EventStream is a generic event stream that supports push and async iteration.
type EventStream[T any, R any] struct {
	mu         sync.Mutex
	queue      []T
	waiting    []chan T
	done       bool
	final      R
	hasFinal   bool
	isComplete func(T) bool
	extract    func(T) R
}

// NewEventStream creates an EventStream.
func NewEventStream[T any, R any](isComplete func(T) bool, extract func(T) R) *EventStream[T, R] {
	return &EventStream[T, R]{isComplete: isComplete, extract: extract}
}

// Push delivers an event to a waiting consumer or queues it.
func (s *EventStream[T, R]) Push(event T) {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	if s.isComplete(event) {
		s.done = true
		s.final = s.extract(event)
		s.hasFinal = true
	}
	if len(s.waiting) > 0 {
		ch := s.waiting[0]
		s.waiting = s.waiting[1:]
		s.mu.Unlock()
		ch <- event
		return
	}
	s.queue = append(s.queue, event)
	s.mu.Unlock()
}

// End marks the stream as done, optionally setting the final result.
func (s *EventStream[T, R]) End(result *R) {
	s.mu.Lock()
	s.done = true
	if result != nil {
		s.final = *result
		s.hasFinal = true
	}
	waiting := s.waiting
	s.waiting = nil
	s.mu.Unlock()
	for _, ch := range waiting {
		close(ch)
	}
}

// Next returns the next event, or (zero, false) when the stream is done.
func (s *EventStream[T, R]) Next() (T, bool) {
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			event := s.queue[0]
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return event, true
		}
		if s.done {
			s.mu.Unlock()
			var zero T
			return zero, false
		}
		ch := make(chan T, 1)
		s.waiting = append(s.waiting, ch)
		s.mu.Unlock()
		event, ok := <-ch
		if !ok {
			var zero T
			return zero, false
		}
		return event, true
	}
}

// Result returns the final result once the stream is complete.
func (s *EventStream[T, R]) Result() (R, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.final, s.hasFinal
}

// AssistantMessageEventStream is an EventStream of assistant message events.
type AssistantMessageEventStream = EventStream[AssistantMessageEvent, AssistantMessage]

// NewAssistantMessageEventStream creates an assistant message event stream.
func NewAssistantMessageEventStream() *AssistantMessageEventStream {
	return NewEventStream[AssistantMessageEvent, AssistantMessage](
		func(e AssistantMessageEvent) bool {
			return e.Type == AssistantEventDone || e.Type == AssistantEventError
		},
		func(e AssistantMessageEvent) AssistantMessage {
			if e.Type == AssistantEventDone && e.Message != nil {
				return *e.Message
			}
			if e.Type == AssistantEventError && e.Error != nil {
				return *e.Error
			}
			return AssistantMessage{}
		},
	)
}
