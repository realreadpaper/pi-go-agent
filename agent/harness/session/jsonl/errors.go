package jsonl

import (
	"fmt"

	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

// FileResult unwraps a file Result or returns a SessionError.
func FileResult[T any](result harness.Result[T, *harness.FileError], message string) (T, error) {
	if result.IsErr() {
		code := session.SessionErrorStorage
		if result.Error().Code == harness.FileErrorNotFound {
			code = session.SessionErrorNotFound
		}
		return result.Value(), session.NewSessionError(code, message+": "+result.Error().Message, result.Error())
	}
	return result.Value(), nil
}

// InvalidFile creates a SessionError for an invalid file.
func InvalidFile(path string, line int, cause error) *session.SessionError {
	return session.NewSessionError(session.SessionErrorInvalidEntry,
		fmt.Sprintf("Invalid JSONL v4 session %s: line %d %s", path, line, cause.Error()), cause)
}
