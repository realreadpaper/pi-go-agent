package session

import "encoding/json"

// SessionContext is the context built from session entries.
type SessionContext struct {
	Messages        []json.RawMessage
	ThinkingLevel   string
	Model           *ModelRef
	ActiveToolNames []string
}

// ModelRef references a model.
type ModelRef struct {
	Provider string
	ModelID  string
}

// ContextEntryTransform transforms entries before building context.
type ContextEntryTransform func(entries []*Entry) []*Entry

// CustomEntryContextMessageProjector projects a custom entry to messages.
type CustomEntryContextMessageProjector func(entry *Entry, index int, entries []*Entry) []json.RawMessage

// SessionContextBuildOptions are options for building context.
type SessionContextBuildOptions struct {
	EntryTransforms []ContextEntryTransform
	EntryProjectors map[string]CustomEntryContextMessageProjector
}

// DefaultContextEntryTransform keeps the last compaction and everything after it.
func DefaultContextEntryTransform(pathEntries []*Entry) []*Entry {
	compactionIndex := -1
	for i := len(pathEntries) - 1; i >= 0; i-- {
		if pathEntries[i].Type == "compaction" {
			compactionIndex = i
			break
		}
	}
	if compactionIndex == -1 {
		return pathEntries
	}
	out := make([]*Entry, 0, len(pathEntries)-compactionIndex)
	out = append(out, pathEntries[compactionIndex])
	out = append(out, pathEntries[compactionIndex+1:]...)
	return out
}

// BuildContextEntries applies the default transform and any custom transforms.
func BuildContextEntries(pathEntries []*Entry, options SessionContextBuildOptions) []*Entry {
	entries := DefaultContextEntryTransform(pathEntries)
	for _, transform := range options.EntryTransforms {
		entries = transform(entries)
	}
	return entries
}

// SessionEntryToContextMessages converts an entry to context messages.
func SessionEntryToContextMessages(entry *Entry, index int, entries []*Entry, options SessionContextBuildOptions) []json.RawMessage {
	switch entry.Type {
	case "message":
		if entry.Message == nil {
			return nil
		}
		return []json.RawMessage{entry.Message}
	case "compaction":
		var out []json.RawMessage
		summary := map[string]any{
			"role": "compactionSummary", "summary": entry.Summary, "tokensBefore": entry.TokensBefore, "timestamp": entry.Timestamp,
		}
		b, _ := json.Marshal(summary)
		out = append(out, b)
		out = append(out, entry.RetainedTail...)
		return out
	case "branch_summary":
		if entry.Summary == "" {
			return nil
		}
		summary := map[string]any{
			"role": "branchSummary", "summary": entry.Summary, "fromId": entry.FromID, "timestamp": entry.Timestamp,
		}
		b, _ := json.Marshal(summary)
		return []json.RawMessage{b}
	case "custom":
		if projector, ok := options.EntryProjectors[entry.CustomType]; ok {
			return projector(entry, index, entries)
		}
		return nil
	}
	return nil
}

// BuildSessionContext builds a session context from path entries.
func BuildSessionContext(pathEntries []*Entry, options SessionContextBuildOptions) SessionContext {
	state := deriveSessionContextState(pathEntries)
	contextEntries := BuildContextEntries(pathEntries, options)
	var messages []json.RawMessage
	for i, entry := range contextEntries {
		messages = append(messages, SessionEntryToContextMessages(entry, i, contextEntries, options)...)
	}
	return SessionContext{Messages: messages, ThinkingLevel: state.ThinkingLevel, Model: state.Model, ActiveToolNames: state.ActiveToolNames}
}

func deriveSessionContextState(pathEntries []*Entry) SessionContext {
	ctx := SessionContext{ThinkingLevel: "off"}
	for _, entry := range pathEntries {
		switch entry.Type {
		case "thinking_level_change":
			ctx.ThinkingLevel = entry.ThinkingLevel
		case "model_change":
			ctx.Model = &ModelRef{Provider: entry.Provider, ModelID: entry.ModelID}
		case "active_tools_change":
			ctx.ActiveToolNames = entry.ActiveToolNames
		}
	}
	return ctx
}
