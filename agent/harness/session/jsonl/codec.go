package jsonl

import (
	"encoding/json"

	"github.com/earendil-works/pi/go/agent/harness/session"
)

// JsonlDecodeError is a JSONL decode error.
type JsonlDecodeError struct {
	Kind    string // "syntax" | "schema"
	Message string
	Cause   error
}

func (e *JsonlDecodeError) Error() string { return e.Message }

// JsonlV4Header is the header of a v4 JSONL session.
type JsonlV4Header struct {
	Kind                    string         `json:"kind"`
	Version                 int            `json:"version"`
	ID                      string         `json:"id"`
	CreatedAt               int64          `json:"createdAt"`
	Cwd                     string         `json:"cwd"`
	ParentSessionID         string         `json:"parentSessionId,omitempty"`
	LegacyParentSessionPath string         `json:"legacyParentSessionPath,omitempty"`
	Metadata                map[string]any `json:"metadata,omitempty"`
}

// JsonlSessionMetadata is JSONL session metadata.
type JsonlSessionMetadata struct {
	session.SessionMetadata
	Cwd                     string         `json:"cwd"`
	Path                    string         `json:"path"`
	ModifiedAt              int64          `json:"modifiedAt"`
	SourceFormat            int            `json:"sourceFormat"`
	LegacyParentSessionPath string         `json:"legacyParentSessionPath,omitempty"`
	Metadata                map[string]any `json:"metadata,omitempty"`
}

var entryTypes = map[string]bool{
	"message": true, "model_change": true, "thinking_level_change": true,
	"active_tools_change": true, "compaction": true, "branch_summary": true, "custom": true,
}

var recordTypes = map[string]bool{
	"operation_started": true, "abort_requested": true, "operation_finished": true,
	"step_attempt": true, "tool_started": true, "queue_enqueued": true,
	"queue_cancelled": true, "write_deferred": true, "usage": true,
}

var operationKinds = map[string]bool{"run": true, "compaction": true, "navigation": true}

func isObject(v any) bool {
	_, ok := v.(map[string]any)
	return ok
}

func parseObject(line string) (map[string]any, error) {
	var value any
	if err := json.Unmarshal([]byte(line), &value); err != nil {
		return nil, &JsonlDecodeError{Kind: "syntax", Message: "is not valid JSON", Cause: err}
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, &JsonlDecodeError{Kind: "schema", Message: "is not a JSON object"}
	}
	return obj, nil
}

func requireString(v any, field string) (string, error) {
	s, ok := v.(string)
	if !ok {
		return "", &JsonlDecodeError{Kind: "schema", Message: "has invalid " + field}
	}
	return s, nil
}

func requireSequence(v any) (int, error) {
	f, ok := v.(float64)
	if !ok || f <= 0 || f != float64(int(f)) {
		return 0, &JsonlDecodeError{Kind: "schema", Message: "has invalid seq"}
	}
	return int(f), nil
}

func requireTimestamp(v any) (int64, error) {
	f, ok := v.(float64)
	if !ok || f < 0 {
		return 0, &JsonlDecodeError{Kind: "schema", Message: "has invalid timestamp"}
	}
	return int64(f), nil
}

func requireNullableID(v any, field string) (string, error) {
	if v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", &JsonlDecodeError{Kind: "schema", Message: "has invalid " + field}
	}
	return s, nil
}

// ParseHeader parses a header line.
func ParseHeader(line string) (*JsonlV4Header, error) {
	value, err := parseObject(line)
	if err != nil {
		return nil, err
	}
	if value["kind"] != "header" {
		return nil, &JsonlDecodeError{Kind: "schema", Message: "is not a header"}
	}
	if value["version"] != float64(4) {
		return nil, &JsonlDecodeError{Kind: "schema", Message: "has unsupported session version"}
	}
	id, err := requireString(value["id"], "id")
	if err != nil {
		return nil, err
	}
	createdAt, err := requireTimestamp(value["createdAt"])
	if err != nil {
		return nil, err
	}
	cwd, err := requireString(value["cwd"], "cwd")
	if err != nil {
		return nil, err
	}
	header := &JsonlV4Header{Kind: "header", Version: 4, ID: id, CreatedAt: createdAt, Cwd: cwd}
	if v, ok := value["parentSessionId"].(string); ok {
		header.ParentSessionID = v
	}
	if v, ok := value["legacyParentSessionPath"].(string); ok {
		header.LegacyParentSessionPath = v
	}
	if v, ok := value["metadata"].(map[string]any); ok {
		header.Metadata = v
	}
	return header, nil
}

// EncodeHeader encodes a header line.
func EncodeHeader(header *JsonlV4Header) string {
	b, _ := json.Marshal(header)
	return string(b) + "\n"
}

// MetadataFromHeader builds metadata from a header.
func MetadataFromHeader(header *JsonlV4Header, path string, modifiedAt int64) JsonlSessionMetadata {
	return JsonlSessionMetadata{
		SessionMetadata: session.SessionMetadata{ID: header.ID, CreatedAt: header.CreatedAt, ParentSessionID: header.ParentSessionID},
		Cwd:             header.Cwd, Path: path, ModifiedAt: modifiedAt, SourceFormat: 4,
		LegacyParentSessionPath: header.LegacyParentSessionPath, Metadata: header.Metadata,
	}
}

// ParseMutation parses a mutation line.
func ParseMutation(line string) (*session.SessionMutation, error) {
	value, err := parseObject(line)
	if err != nil {
		return nil, err
	}
	seq, err := requireSequence(value["seq"])
	if err != nil {
		return nil, err
	}
	kind, _ := value["kind"].(string)
	switch kind {
	case "entry":
		return parseEntryMutation(value, seq)
	case "record":
		return parseRecordMutation(value, seq)
	case "lane":
		lane, err := requireString(value["lane"], "lane")
		if err != nil {
			return nil, err
		}
		leafID, err := requireNullableID(value["leafId"], "leafId")
		if err != nil {
			return nil, err
		}
		return &session.SessionMutation{Kind: "lane", Seq: seq, Lane: lane, LeafID: leafID}, nil
	case "fact":
		return parseFactMutation(value, seq)
	default:
		return nil, &JsonlDecodeError{Kind: "schema", Message: "has unknown mutation kind"}
	}
}

func parseEntryMutation(value map[string]any, seq int) (*session.SessionMutation, error) {
	lane := ""
	if v, ok := value["lane"].(string); ok {
		lane = v
	}
	id, err := requireString(value["id"], "id")
	if err != nil {
		return nil, err
	}
	entryType, err := requireString(value["type"], "entry type")
	if err != nil {
		return nil, err
	}
	if !entryTypes[entryType] {
		return nil, &JsonlDecodeError{Kind: "schema", Message: "has unknown entry type " + entryType}
	}
	parentID, err := requireNullableID(value["parentId"], "parentId")
	if err != nil {
		return nil, err
	}
	timestamp, err := requireTimestamp(value["timestamp"])
	if err != nil {
		return nil, err
	}
	if entryType == "custom" {
		if _, err := requireString(value["customType"], "customType"); err != nil {
			return nil, err
		}
	}
	entry := &session.Entry{
		Type: entryType, ID: id, Seq: seq, ParentID: parentID, Timestamp: timestamp,
	}
	// Copy message if present.
	if msg, ok := value["message"]; ok {
		b, _ := json.Marshal(msg)
		entry.Message = b
	}
	if v, ok := value["terminate"].(bool); ok {
		entry.Terminate = v
	}
	if v, ok := value["provider"].(string); ok {
		entry.Provider = v
	}
	if v, ok := value["modelId"].(string); ok {
		entry.ModelID = v
	}
	if v, ok := value["thinkingLevel"].(string); ok {
		entry.ThinkingLevel = v
	}
	if v, ok := value["activeToolNames"].([]any); ok {
		for _, n := range v {
			if s, ok := n.(string); ok {
				entry.ActiveToolNames = append(entry.ActiveToolNames, s)
			}
		}
	}
	if v, ok := value["summary"].(string); ok {
		entry.Summary = v
	}
	if v, ok := value["retainedTail"].([]any); ok {
		for _, t := range v {
			b, _ := json.Marshal(t)
			entry.RetainedTail = append(entry.RetainedTail, b)
		}
	}
	if v, ok := value["tokensBefore"].(float64); ok {
		entry.TokensBefore = int(v)
	}
	if v, ok := value["fromId"].(string); ok {
		entry.FromID = v
	}
	if v, ok := value["customType"].(string); ok {
		entry.CustomType = v
	}
	if v, ok := value["data"]; ok {
		entry.Data = v
	}
	return &session.SessionMutation{Kind: "entry", Lane: lane, Entry: entry}, nil
}

func parseRecordMutation(value map[string]any, seq int) (*session.SessionMutation, error) {
	id, err := requireString(value["id"], "id")
	if err != nil {
		return nil, err
	}
	lane, err := requireString(value["lane"], "lane")
	if err != nil {
		return nil, err
	}
	recordType, err := requireString(value["type"], "record type")
	if err != nil {
		return nil, err
	}
	if !recordTypes[recordType] {
		return nil, &JsonlDecodeError{Kind: "schema", Message: "has unknown record type " + recordType}
	}
	timestamp, err := requireTimestamp(value["timestamp"])
	if err != nil {
		return nil, err
	}
	record := &session.LaneRecord{
		RecordBase: session.RecordBase{ID: id, Seq: seq, Lane: lane, Timestamp: timestamp},
		Type:       recordType,
	}
	if v, ok := value["runId"].(string); ok {
		record.RunID = v
	}
	if v, ok := value["outcome"].(string); ok {
		record.Outcome = v
	}
	if v, ok := value["step"].(string); ok {
		record.Step = v
	}
	if v, ok := value["attempt"].(float64); ok {
		record.Attempt = int(v)
	}
	if v, ok := value["resultEntryId"].(string); ok {
		record.ResultEntryID = v
	}
	if v, ok := value["compactionReason"].(string); ok {
		record.CompactionReason = v
	}
	if v, ok := value["toolCallId"].(string); ok {
		record.ToolCallID = v
	}
	if v, ok := value["toolName"].(string); ok {
		record.ToolName = v
	}
	if v, ok := value["queue"].(string); ok {
		record.Queue = v
	}
	if v, ok := value["entryId"].(string); ok {
		record.EntryID = v
	}
	if v, ok := value["sourceLeafId"].(string); ok {
		record.SourceLeafID = v
	}
	if v, ok := value["intent"].(map[string]any); ok {
		if kind, ok := v["kind"].(string); ok {
			record.Intent.Kind = kind
		}
	}
	return &session.SessionMutation{Kind: "record", Record: record}, nil
}

func parseFactMutation(value map[string]any, seq int) (*session.SessionMutation, error) {
	fact, _ := value["fact"].(string)
	switch fact {
	case "name":
		name := ""
		if v, ok := value["name"].(string); ok {
			name = v
		}
		return &session.SessionMutation{Kind: "fact", Seq: seq, Fact: "name", Name: name}, nil
	case "label":
		targetID, err := requireString(value["targetId"], "targetId")
		if err != nil {
			return nil, err
		}
		label := ""
		if v, ok := value["label"].(string); ok {
			label = v
		}
		return &session.SessionMutation{Kind: "fact", Seq: seq, Fact: "label", TargetID: targetID, Label: label}, nil
	default:
		return nil, &JsonlDecodeError{Kind: "schema", Message: "has unknown fact type"}
	}
}

// EncodeMutation encodes a mutation line.
func EncodeMutation(m *session.SessionMutation) string {
	var v any
	switch m.Kind {
	case "entry":
		entry := map[string]any{
			"kind": "entry", "seq": m.Entry.Seq, "id": m.Entry.ID, "type": m.Entry.Type,
			"parentId": m.Entry.ParentID, "timestamp": m.Entry.Timestamp,
		}
		if m.Lane != "" {
			entry["lane"] = m.Lane
		}
		if m.Entry.Message != nil {
			var msg any
			_ = json.Unmarshal(m.Entry.Message, &msg)
			entry["message"] = msg
		}
		if m.Entry.Terminate {
			entry["terminate"] = true
		}
		if m.Entry.Provider != "" {
			entry["provider"] = m.Entry.Provider
		}
		if m.Entry.ModelID != "" {
			entry["modelId"] = m.Entry.ModelID
		}
		if m.Entry.ThinkingLevel != "" {
			entry["thinkingLevel"] = m.Entry.ThinkingLevel
		}
		if len(m.Entry.ActiveToolNames) > 0 {
			entry["activeToolNames"] = m.Entry.ActiveToolNames
		}
		if m.Entry.Summary != "" {
			entry["summary"] = m.Entry.Summary
		}
		if len(m.Entry.RetainedTail) > 0 {
			var tail []any
			for _, t := range m.Entry.RetainedTail {
				var tv any
				_ = json.Unmarshal(t, &tv)
				tail = append(tail, tv)
			}
			entry["retainedTail"] = tail
		}
		if m.Entry.TokensBefore != 0 {
			entry["tokensBefore"] = m.Entry.TokensBefore
		}
		if m.Entry.FromID != "" {
			entry["fromId"] = m.Entry.FromID
		}
		if m.Entry.CustomType != "" {
			entry["customType"] = m.Entry.CustomType
		}
		if m.Entry.Data != nil {
			entry["data"] = m.Entry.Data
		}
		v = entry
	case "record":
		record := map[string]any{
			"kind": "record", "seq": m.Record.Seq, "id": m.Record.ID, "lane": m.Record.Lane,
			"type": m.Record.Type, "timestamp": m.Record.Timestamp,
		}
		if m.Record.RunID != "" {
			record["runId"] = m.Record.RunID
		}
		if m.Record.Outcome != "" {
			record["outcome"] = m.Record.Outcome
		}
		if m.Record.Step != "" {
			record["step"] = m.Record.Step
		}
		if m.Record.Attempt != 0 {
			record["attempt"] = m.Record.Attempt
		}
		if m.Record.ResultEntryID != "" {
			record["resultEntryId"] = m.Record.ResultEntryID
		}
		if m.Record.CompactionReason != "" {
			record["compactionReason"] = m.Record.CompactionReason
		}
		if m.Record.ToolCallID != "" {
			record["toolCallId"] = m.Record.ToolCallID
		}
		if m.Record.ToolName != "" {
			record["toolName"] = m.Record.ToolName
		}
		if m.Record.Queue != "" {
			record["queue"] = m.Record.Queue
		}
		if m.Record.EntryID != "" {
			record["entryId"] = m.Record.EntryID
		}
		if m.Record.SourceLeafID != "" {
			record["sourceLeafId"] = m.Record.SourceLeafID
		}
		if m.Record.Intent.Kind != "" {
			record["intent"] = map[string]any{"kind": m.Record.Intent.Kind}
		}
		v = record
	case "lane":
		v = map[string]any{"kind": "lane", "seq": m.Seq, "lane": m.Lane, "leafId": m.LeafID}
	case "fact":
		if m.Fact == "name" {
			v = map[string]any{"kind": "fact", "seq": m.Seq, "fact": "name", "name": m.Name}
		} else {
			v = map[string]any{"kind": "fact", "seq": m.Seq, "fact": "label", "targetId": m.TargetID, "label": m.Label}
		}
	}
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}
