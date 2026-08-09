package tools

import (
	"sync"

	"github.com/earendil-works/pi/go/agent/harness"
)

type mutationQueueState struct {
	mu     sync.Mutex
	queues map[string]*sync.Mutex
}

var (
	statesMu sync.Mutex
	states   = map[harness.ExecutionEnv]*mutationQueueState{}
)

func getState(env harness.ExecutionEnv) *mutationQueueState {
	statesMu.Lock()
	defer statesMu.Unlock()
	state, ok := states[env]
	if !ok {
		state = &mutationQueueState{queues: map[string]*sync.Mutex{}}
		states[env] = state
	}
	return state
}

func getMutationQueueKey(env harness.ExecutionEnv, path string) (string, error) {
	absolutePath := harness.GetOrThrow(env.AbsolutePath(path, nil))
	canonicalPath := env.CanonicalPath(absolutePath, nil)
	if canonicalPath.IsOk() {
		return canonicalPath.Value(), nil
	}
	if canonicalPath.Error().Code == harness.FileErrorNotFound || canonicalPath.Error().Code == harness.FileErrorNotSupported {
		return absolutePath, nil
	}
	return "", canonicalPath.Error()
}

// WithFileMutationQueue serializes file mutations targeting the same
// environment and canonical path.
func WithFileMutationQueue[T any](env harness.ExecutionEnv, path string, fn func() (T, error)) (T, error) {
	key, err := getMutationQueueKey(env, path)
	if err != nil {
		var zero T
		return zero, err
	}

	state := getState(env)
	state.mu.Lock()
	mu, ok := state.queues[key]
	if !ok {
		mu = &sync.Mutex{}
		state.queues[key] = mu
	}
	state.mu.Unlock()

	mu.Lock()
	defer func() {
		mu.Unlock()
		state.mu.Lock()
		if state.queues[key] == mu {
			delete(state.queues, key)
		}
		state.mu.Unlock()
	}()

	return fn()
}
