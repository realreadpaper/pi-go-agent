package tools

import (
	"context"
	"strings"

	"github.com/earendil-works/pi/go/agent/harness"
)

const narrowNoBreakSpace = "\u202F"

func normalizeToolPath(path string) string {
	normalized := strings.Map(func(r rune) rune {
		switch r {
		case '\u00A0', '\u2000', '\u2001', '\u2002', '\u2003', '\u2004', '\u2005', '\u2006', '\u2007', '\u2008', '\u2009', '\u200A', '\u202F', '\u205F', '\u3000':
			return ' '
		}
		return r
	}, path)
	if strings.HasPrefix(normalized, "@") {
		return normalized[1:]
	}
	return normalized
}

// ResolveToolPath resolves a tool path to an absolute path.
func ResolveToolPath(env harness.ExecutionEnv, path string, ctx context.Context) (string, error) {
	return harness.GetOrThrow(env.AbsolutePath(normalizeToolPath(path), ctx)), nil
}

// ResolveReadToolPath resolves a read tool path, trying several variants.
func ResolveReadToolPath(env harness.ExecutionEnv, path string, ctx context.Context) (string, error) {
	resolved, err := ResolveToolPath(env, path, ctx)
	if err != nil {
		return "", err
	}
	variants := []string{
		resolved,
		strings.ReplaceAll(resolved, " AM.", narrowNoBreakSpace+"AM."),
		strings.ReplaceAll(resolved, " PM.", narrowNoBreakSpace+"PM."),
		strings.ReplaceAll(resolved, "'", "\u2019"),
	}
	seen := map[string]bool{}
	for _, variant := range variants {
		if seen[variant] {
			continue
		}
		seen[variant] = true
		exists := harness.GetOrThrow(env.Exists(variant, ctx))
		if exists {
			return variant, nil
		}
	}
	return resolved, nil
}
