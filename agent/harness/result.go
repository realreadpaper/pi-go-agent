package harness

import "fmt"

// TaggedError is an error with a stable tag used for matching.
type TaggedError struct {
	Tag     string
	Message string
	Props   map[string]any
}

func (e *TaggedError) Error() string {
	return e.Message
}

// NewTaggedError creates a TaggedError with the given tag, message, and props.
func NewTaggedError(tag, message string, props map[string]any) *TaggedError {
	return &TaggedError{Tag: tag, Message: message, Props: props}
}

// IsTagged reports whether err is a TaggedError with the given tag.
func IsTagged(err error, tag string) bool {
	te, ok := err.(*TaggedError)
	return ok && te.Tag == tag
}

// MatchError dispatches on a TaggedError's tag.
func MatchError(err error, matchers map[string]func(err *TaggedError) any) any {
	te, ok := err.(*TaggedError)
	if !ok {
		panic(fmt.Sprintf("MatchError: expected TaggedError, got %T", err))
	}
	matcher, ok := matchers[te.Tag]
	if !ok {
		panic(fmt.Sprintf("MatchError: no matcher for tag %q", te.Tag))
	}
	return matcher(te)
}
