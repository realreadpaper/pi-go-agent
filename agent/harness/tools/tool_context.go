package tools

import (
	"context"

	"github.com/earendil-works/pi/go/agent/harness"
)

// ExecutionToolContext is the filesystem and shell context required by the
// built-in execution tools.
type ExecutionToolContext struct {
	Env harness.ExecutionEnv
}

type envKey struct{}

// WithEnv stores an ExecutionEnv in the context for tool execution.
func WithEnv(ctx context.Context, env harness.ExecutionEnv) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// EnvFromContext returns the ExecutionEnv stored in the context.
func EnvFromContext(ctx context.Context) harness.ExecutionEnv {
	env, _ := ctx.Value(envKey{}).(harness.ExecutionEnv)
	return env
}
