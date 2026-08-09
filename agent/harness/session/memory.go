package session

import (
	"encoding/json"
	"fmt"
	"time"
)

// InMemorySessionStorage is an in-memory SessionStorage.
type InMemorySessionStorage struct {
	metadata SessionMetadata
	state    *SessionState
}

// NewInMemorySessionStorage creates an in-memory storage.
func NewInMemorySessionStorage(metadata SessionMetadata) *InMemorySessionStorage {
	return &InMemorySessionStorage{metadata: metadata, state: NewSessionState()}
}

// Fork creates a forked storage.
func (s *InMemorySessionStorage) Fork(metadata SessionMetadata, opts ForkOptions) *InMemorySessionStorage {
	storage := NewInMemorySessionStorage(metadata)
	for _, m := range s.state.CreateForkMutations(opts) {
		_ = storage.state.ApplyMutation(m)
	}
	return storage
}

// GetMetadata returns metadata.
func (s *InMemorySessionStorage) GetMetadata() (SessionMetadata, error) { return s.metadata, nil }

// GetLanes returns lanes.
func (s *InMemorySessionStorage) GetLanes() ([]LanePointer, error) { return s.state.GetLanes(), nil }

// CreateLane creates a lane.
func (s *InMemorySessionStorage) CreateLane(lane string, at string) error {
	if err := s.state.ValidateNewLane(lane); err != nil {
		return err
	}
	if err := s.state.ValidateTarget(at); err != nil {
		return err
	}
	return s.state.ApplyMutation(&SessionMutation{Kind: "lane", Seq: s.state.NextSequence(), Lane: lane, LeafID: at})
}

// MoveLane moves a lane.
func (s *InMemorySessionStorage) MoveLane(lane string, to string) error {
	if _, err := s.state.RequireLane(lane); err != nil {
		return err
	}
	if err := s.state.ValidateTarget(to); err != nil {
		return err
	}
	return s.state.ApplyMutation(&SessionMutation{Kind: "lane", Seq: s.state.NextSequence(), Lane: lane, LeafID: to})
}

// AppendEntry appends an entry.
func (s *InMemorySessionStorage) AppendEntry(newEntry *ProvisionedEntry, lane string) (*Entry, error) {
	parentID, err := s.state.RequireLane(lane)
	if err != nil {
		return nil, err
	}
	if err := s.state.ValidateUnusedID(newEntry.ID); err != nil {
		return nil, err
	}
	entry := &Entry{
		Type: newEntry.Type, ID: newEntry.ID, Seq: s.state.NextSequence(), ParentID: parentID,
		Timestamp: time.Now().UnixMilli(), Message: newEntry.Message, Terminate: newEntry.Terminate,
		Provider: newEntry.Provider, ModelID: newEntry.ModelID, ThinkingLevel: newEntry.ThinkingLevel,
		ActiveToolNames: newEntry.ActiveToolNames, Summary: newEntry.Summary, RetainedTail: newEntry.RetainedTail,
		TokensBefore: newEntry.TokensBefore, FromID: newEntry.FromID, CustomType: newEntry.CustomType,
		Data: newEntry.Data, Usage: newEntry.Usage,
	}
	if err := s.state.ApplyMutation(&SessionMutation{Kind: "entry", Lane: lane, Entry: entry}); err != nil {
		return nil, err
	}
	return entry, nil
}

// AppendRecord appends a record.
func (s *InMemorySessionStorage) AppendRecord(newRecord *NewRecord) (*LaneRecord, error) {
	if _, err := s.state.RequireLane(newRecord.Lane); err != nil {
		return nil, err
	}
	if err := s.state.ValidateUnusedID(newRecord.ID); err != nil {
		return nil, err
	}
	openOps := s.state.FindOpenOperations(newRecord.Lane, 1)
	if newRecord.Type == "operation_started" && len(openOps) > 0 {
		return nil, NewSessionError(SessionErrorStorage, "Lane "+newRecord.Lane+" already has an open operation "+openOps[0].ID, nil)
	}
	record := &LaneRecord{
		RecordBase: RecordBase{ID: newRecord.ID, Seq: s.state.NextSequence(), Lane: newRecord.Lane, Timestamp: time.Now().UnixMilli()},
		Type:       newRecord.Type, SourceLeafID: newRecord.SourceLeafID, Intent: newRecord.Intent, RunID: newRecord.RunID,
		Outcome: newRecord.Outcome, Error: newRecord.Error, Step: newRecord.Step, Attempt: newRecord.Attempt,
		ResultEntryID: newRecord.ResultEntryID, CompactionReason: newRecord.CompactionReason,
		AssistantEntryID: newRecord.AssistantEntryID, ToolIndex: newRecord.ToolIndex, ToolCallID: newRecord.ToolCallID,
		ToolName: newRecord.ToolName, EffectiveArgs: newRecord.EffectiveArgs, Replay: newRecord.Replay,
		Queue: newRecord.Queue, Target: newRecord.Target, EntryID: newRecord.EntryID, Usage: newRecord.Usage,
		Cause: newRecord.Cause, StopReason: newRecord.StopReason, Details: newRecord.Details,
	}
	if err := s.state.ApplyMutation(&SessionMutation{Kind: "record", Record: record}); err != nil {
		return nil, err
	}
	return record, nil
}

// GetEntry returns an entry.
func (s *InMemorySessionStorage) GetEntry(id string) (*Entry, error) {
	return s.state.GetEntry(id), nil
}

// FindEntries finds entries.
func (s *InMemorySessionStorage) FindEntries(q EntryQuery) ([]*Entry, error) {
	return s.state.FindEntries(q), nil
}

// FindEntriesOnBranch finds entries on a branch.
func (s *InMemorySessionStorage) FindEntriesOnBranch(q EntryQuery, bounds BranchBounds, start string) ([]*Entry, error) {
	return s.state.FindEntriesOnBranch(q, bounds, start), nil
}

// FindRecords finds records.
func (s *InMemorySessionStorage) FindRecords(q RecordQuery) ([]*LaneRecord, error) {
	return s.state.FindRecords(q), nil
}

// FindOpenOperations finds open operations.
func (s *InMemorySessionStorage) FindOpenOperations(lane string, limit int) ([]*OperationStartedRecord, error) {
	return s.state.FindOpenOperations(lane, limit), nil
}

// GetLog returns the log.
func (s *InMemorySessionStorage) GetLog(opts LogOptions) ([]*LogItem, error) {
	return s.state.GetLog(opts), nil
}

// GetName returns the name.
func (s *InMemorySessionStorage) GetName() (string, bool, error) {
	name, ok := s.state.GetName()
	return name, ok, nil
}

// SetName sets the name.
func (s *InMemorySessionStorage) SetName(name string) error {
	return s.state.ApplyMutation(&SessionMutation{Kind: "fact", Seq: s.state.NextSequence(), Fact: "name", Name: name})
}

// GetLabel returns a label.
func (s *InMemorySessionStorage) GetLabel(id string) (string, bool, error) {
	label, ok := s.state.GetLabel(id)
	return label, ok, nil
}

// SetLabel sets a label.
func (s *InMemorySessionStorage) SetLabel(id string, label string) error {
	if err := s.state.ValidateTarget(id); err != nil {
		return err
	}
	return s.state.ApplyMutation(&SessionMutation{Kind: "fact", Seq: s.state.NextSequence(), Fact: "label", TargetID: id, Label: label})
}

// GetStats returns stats.
func (s *InMemorySessionStorage) GetStats() (SessionStats, error) { return s.state.GetStats(), nil }

// InMemorySessionRepo is an in-memory SessionRepo.
type InMemorySessionRepo struct {
	sessions map[string]*InMemorySessionStorage
}

// NewInMemorySessionRepo creates an in-memory repo.
func NewInMemorySessionRepo() *InMemorySessionRepo {
	return &InMemorySessionRepo{sessions: map[string]*InMemorySessionStorage{}}
}

// Create creates a session.
func (r *InMemorySessionRepo) Create(opts SessionCreateOptions) (*Session, error) {
	id := opts.ID
	if id == "" {
		id = fmt.Sprintf("sess-%d", time.Now().UnixNano())
	}
	if _, ok := r.sessions[id]; ok {
		return nil, NewSessionError(SessionErrorAlreadyExists, "Session already exists: "+id, nil)
	}
	storage := NewInMemorySessionStorage(SessionMetadata{ID: id, CreatedAt: time.Now().UnixMilli(), ParentSessionID: opts.ParentSessionID})
	r.sessions[id] = storage
	return NewSession(storage, nil), nil
}

// Open opens a session.
func (r *InMemorySessionRepo) Open(metadata SessionMetadata) (*Session, error) {
	storage, ok := r.sessions[metadata.ID]
	if !ok {
		return nil, NewSessionError(SessionErrorNotFound, "Session not found: "+metadata.ID, nil)
	}
	return NewSession(storage, nil), nil
}

// List lists sessions.
func (r *InMemorySessionRepo) List() ([]SessionMetadata, error) {
	var out []SessionMetadata
	for _, storage := range r.sessions {
		md, _ := storage.GetMetadata()
		out = append(out, md)
	}
	return out, nil
}

// Delete deletes a session.
func (r *InMemorySessionRepo) Delete(metadata SessionMetadata) error {
	delete(r.sessions, metadata.ID)
	return nil
}

// Fork forks a session.
func (r *InMemorySessionRepo) Fork(source SessionMetadata, opts ForkOptions) (*Session, error) {
	sourceStorage, ok := r.sessions[source.ID]
	if !ok {
		return nil, NewSessionError(SessionErrorNotFound, "Session not found: "+source.ID, nil)
	}
	id := opts.EntryID
	if id == "" {
		id = fmt.Sprintf("sess-%d", time.Now().UnixNano())
	}
	if _, ok := r.sessions[id]; ok {
		return nil, NewSessionError(SessionErrorAlreadyExists, "Session already exists: "+id, nil)
	}
	storage := sourceStorage.Fork(SessionMetadata{ID: id, CreatedAt: time.Now().UnixMilli(), ParentSessionID: source.ID}, opts)
	r.sessions[id] = storage
	return NewSession(storage, nil), nil
}

// SessionCreateOptions are options for creating a session.
type SessionCreateOptions struct {
	ID              string
	ParentSessionID string
}

var _ = json.RawMessage{}
