package jsonl

import (
	"strings"
	"sync"
	"time"

	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

// JsonlSessionRepoFileSystem is the filesystem subset used by the JSONL repo.
type JsonlSessionRepoFileSystem interface {
	AbsolutePath(path string) harness.Result[string, *harness.FileError]
	JoinPath(parts []string) harness.Result[string, *harness.FileError]
	ReadTextFile(path string) harness.Result[string, *harness.FileError]
	ReadTextLines(path string, opts *harness.ReadLinesOptions) harness.Result[[]string, *harness.FileError]
	WriteFile(path string, content []byte) harness.Result[struct{}, *harness.FileError]
	AppendFile(path string, content []byte) harness.Result[struct{}, *harness.FileError]
	RenameFile(source, dest string) harness.Result[struct{}, *harness.FileError]
	FileInfo(path string) harness.Result[harness.FileInfo, *harness.FileError]
	ListDir(path string) harness.Result[[]harness.FileInfo, *harness.FileError]
	Exists(path string) harness.Result[bool, *harness.FileError]
	CreateDir(path string, opts *harness.CreateDirOptions) harness.Result[struct{}, *harness.FileError]
	Remove(path string, opts *harness.RemoveOptions) harness.Result[struct{}, *harness.FileError]
}

// FileSystemAdapter adapts a harness.FileSystem to the JSONL repo interface.
type FileSystemAdapter struct {
	FS harness.FileSystem
}

func (a *FileSystemAdapter) AbsolutePath(path string) harness.Result[string, *harness.FileError] {
	return a.FS.AbsolutePath(path, nil)
}
func (a *FileSystemAdapter) JoinPath(parts []string) harness.Result[string, *harness.FileError] {
	return a.FS.JoinPath(parts, nil)
}
func (a *FileSystemAdapter) ReadTextFile(path string) harness.Result[string, *harness.FileError] {
	return a.FS.ReadTextFile(path, nil)
}
func (a *FileSystemAdapter) ReadTextLines(path string, opts *harness.ReadLinesOptions) harness.Result[[]string, *harness.FileError] {
	return a.FS.ReadTextLines(path, opts)
}
func (a *FileSystemAdapter) WriteFile(path string, content []byte) harness.Result[struct{}, *harness.FileError] {
	return a.FS.WriteFile(path, content, nil)
}
func (a *FileSystemAdapter) AppendFile(path string, content []byte) harness.Result[struct{}, *harness.FileError] {
	return a.FS.AppendFile(path, content, nil)
}
func (a *FileSystemAdapter) RenameFile(source, dest string) harness.Result[struct{}, *harness.FileError] {
	return a.FS.RenameFile(source, dest, nil)
}
func (a *FileSystemAdapter) FileInfo(path string) harness.Result[harness.FileInfo, *harness.FileError] {
	return a.FS.FileInfo(path, nil)
}
func (a *FileSystemAdapter) ListDir(path string) harness.Result[[]harness.FileInfo, *harness.FileError] {
	return a.FS.ListDir(path, nil)
}
func (a *FileSystemAdapter) Exists(path string) harness.Result[bool, *harness.FileError] {
	return a.FS.Exists(path, nil)
}
func (a *FileSystemAdapter) CreateDir(path string, opts *harness.CreateDirOptions) harness.Result[struct{}, *harness.FileError] {
	return a.FS.CreateDir(path, opts)
}
func (a *FileSystemAdapter) Remove(path string, opts *harness.RemoveOptions) harness.Result[struct{}, *harness.FileError] {
	return a.FS.Remove(path, opts)
}

// JsonlSessionStorage is a JSONL-backed SessionStorage.
type JsonlSessionStorage struct {
	fs       JsonlSessionRepoFileSystem
	metadata JsonlSessionMetadata
	state    *session.SessionState

	mu   sync.Mutex
	tail chan struct{}
}

// NewJsonlSessionStorage creates a storage.
func NewJsonlSessionStorage(fs JsonlSessionRepoFileSystem, metadata JsonlSessionMetadata) *JsonlSessionStorage {
	return &JsonlSessionStorage{fs: fs, metadata: metadata, state: session.NewSessionState()}
}

// Create creates a new JSONL session file.
func Create(fs JsonlSessionRepoFileSystem, path string, header *JsonlV4Header) (*JsonlSessionStorage, error) {
	if _, err := FileResult(fs.WriteFile(path, []byte(EncodeHeader(header))), "Failed to initialize session "+path); err != nil {
		return nil, err
	}
	info, err := FileResult(fs.FileInfo(path), "Failed to read session metadata "+path)
	if err != nil {
		return nil, err
	}
	return NewJsonlSessionStorage(fs, MetadataFromHeader(header, path, info.MtimeMs)), nil
}

// Load loads a JSONL session file.
func Load(fs JsonlSessionRepoFileSystem, path string) (*JsonlSessionStorage, error) {
	content, err := FileResult(fs.ReadTextFile(path), "Failed to read session "+path)
	if err != nil {
		return nil, err
	}
	physicalLines := strings.Split(content, "\n")
	if len(physicalLines) > 0 && physicalLines[len(physicalLines)-1] == "" {
		physicalLines = physicalLines[:len(physicalLines)-1]
	}
	if len(physicalLines) == 0 || physicalLines[0] == "" {
		return nil, InvalidFile(path, 1, &JsonlDecodeError{Kind: "schema", Message: "is missing a header"})
	}
	header, err := ParseHeader(physicalLines[0])
	if err != nil {
		return nil, InvalidFile(path, 1, err)
	}
	info, err := FileResult(fs.FileInfo(path), "Failed to read session metadata "+path)
	if err != nil {
		return nil, err
	}
	storage := NewJsonlSessionStorage(fs, MetadataFromHeader(header, path, info.MtimeMs))
	for index := 1; index < len(physicalLines); index++ {
		line := physicalLines[index]
		mutation, err := ParseMutation(line)
		if err != nil {
			isTornTail := index == len(physicalLines)-1 && err.(*JsonlDecodeError).Kind == "syntax"
			if isTornTail {
				validPrefix := strings.Join(physicalLines[:index], "\n") + "\n"
				if _, err := FileResult(fs.WriteFile(path, []byte(validPrefix)), "Failed to stage torn-tail repair "+path); err != nil {
					return nil, err
				}
				return storage, nil
			}
			return nil, InvalidFile(path, index+1, err)
		}
		if err := storage.state.ApplyMutation(mutation); err != nil {
			if se, ok := err.(*session.SessionError); ok && se.Code == session.SessionErrorInvalidEntry {
				return nil, InvalidFile(path, index+1, err)
			}
			return nil, err
		}
	}
	if !strings.HasSuffix(content, "\n") {
		if _, err := FileResult(fs.AppendFile(path, []byte("\n")), "Failed to repair unterminated session tail "+path); err != nil {
			return nil, err
		}
	}
	return storage, nil
}

// GetMetadata returns metadata.
func (s *JsonlSessionStorage) GetMetadata() (session.SessionMetadata, error) {
	return s.metadata.SessionMetadata, nil
}

// GetLanes returns lanes.
func (s *JsonlSessionStorage) GetLanes() ([]session.LanePointer, error) {
	return s.state.GetLanes(), nil
}

// CreateLane creates a lane.
func (s *JsonlSessionStorage) CreateLane(lane string, at string) error {
	return s.enqueue(func() error {
		if err := s.state.ValidateNewLane(lane); err != nil {
			return err
		}
		if err := s.state.ValidateTarget(at); err != nil {
			return err
		}
		m := &session.SessionMutation{Kind: "lane", Seq: s.state.NextSequence(), Lane: lane, LeafID: at}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		return s.state.ApplyMutation(m)
	})
}

// MoveLane moves a lane.
func (s *JsonlSessionStorage) MoveLane(lane string, to string) error {
	return s.enqueue(func() error {
		if _, err := s.state.RequireLane(lane); err != nil {
			return err
		}
		if err := s.state.ValidateTarget(to); err != nil {
			return err
		}
		m := &session.SessionMutation{Kind: "lane", Seq: s.state.NextSequence(), Lane: lane, LeafID: to}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		return s.state.ApplyMutation(m)
	})
}

// AppendEntry appends an entry.
func (s *JsonlSessionStorage) AppendEntry(newEntry *session.ProvisionedEntry, lane string) (*session.Entry, error) {
	var result *session.Entry
	err := s.enqueue(func() error {
		parentID, err := s.state.RequireLane(lane)
		if err != nil {
			return err
		}
		if err := s.state.ValidateUnusedID(newEntry.ID); err != nil {
			return err
		}
		entry := &session.Entry{
			Type: newEntry.Type, ID: newEntry.ID, Seq: s.state.NextSequence(), ParentID: parentID,
			Timestamp: time.Now().UnixMilli(), Message: newEntry.Message, Terminate: newEntry.Terminate,
			Provider: newEntry.Provider, ModelID: newEntry.ModelID, ThinkingLevel: newEntry.ThinkingLevel,
			ActiveToolNames: newEntry.ActiveToolNames, Summary: newEntry.Summary, RetainedTail: newEntry.RetainedTail,
			TokensBefore: newEntry.TokensBefore, FromID: newEntry.FromID, CustomType: newEntry.CustomType,
			Data: newEntry.Data, Usage: newEntry.Usage,
		}
		m := &session.SessionMutation{Kind: "entry", Lane: lane, Entry: entry}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		if err := s.state.ApplyMutation(m); err != nil {
			return err
		}
		result = entry
		return nil
	})
	return result, err
}

// AppendRecord appends a record.
func (s *JsonlSessionStorage) AppendRecord(newRecord *session.NewRecord) (*session.LaneRecord, error) {
	var result *session.LaneRecord
	err := s.enqueue(func() error {
		if _, err := s.state.RequireLane(newRecord.Lane); err != nil {
			return err
		}
		if err := s.state.ValidateUnusedID(newRecord.ID); err != nil {
			return err
		}
		openOps := s.state.FindOpenOperations(newRecord.Lane, 1)
		if newRecord.Type == "operation_started" && len(openOps) > 0 {
			return session.NewSessionError(session.SessionErrorStorage, "Lane "+newRecord.Lane+" already has an open operation "+openOps[0].ID, nil)
		}
		record := &session.LaneRecord{
			RecordBase: session.RecordBase{ID: newRecord.ID, Seq: s.state.NextSequence(), Lane: newRecord.Lane, Timestamp: time.Now().UnixMilli()},
			Type:       newRecord.Type, SourceLeafID: newRecord.SourceLeafID, Intent: newRecord.Intent, RunID: newRecord.RunID,
			Outcome: newRecord.Outcome, Error: newRecord.Error, Step: newRecord.Step, Attempt: newRecord.Attempt,
			ResultEntryID: newRecord.ResultEntryID, CompactionReason: newRecord.CompactionReason,
			AssistantEntryID: newRecord.AssistantEntryID, ToolIndex: newRecord.ToolIndex, ToolCallID: newRecord.ToolCallID,
			ToolName: newRecord.ToolName, EffectiveArgs: newRecord.EffectiveArgs, Replay: newRecord.Replay,
			Queue: newRecord.Queue, Target: newRecord.Target, EntryID: newRecord.EntryID, Usage: newRecord.Usage,
			Cause: newRecord.Cause, StopReason: newRecord.StopReason, Details: newRecord.Details,
		}
		m := &session.SessionMutation{Kind: "record", Record: record}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		if err := s.state.ApplyMutation(m); err != nil {
			return err
		}
		result = record
		return nil
	})
	return result, err
}

// GetEntry returns an entry.
func (s *JsonlSessionStorage) GetEntry(id string) (*session.Entry, error) {
	return s.state.GetEntry(id), nil
}

// FindEntries finds entries.
func (s *JsonlSessionStorage) FindEntries(q session.EntryQuery) ([]*session.Entry, error) {
	return s.state.FindEntries(q), nil
}

// FindEntriesOnBranch finds entries on a branch.
func (s *JsonlSessionStorage) FindEntriesOnBranch(q session.EntryQuery, bounds session.BranchBounds, start string) ([]*session.Entry, error) {
	return s.state.FindEntriesOnBranch(q, bounds, start), nil
}

// FindRecords finds records.
func (s *JsonlSessionStorage) FindRecords(q session.RecordQuery) ([]*session.LaneRecord, error) {
	return s.state.FindRecords(q), nil
}

// FindOpenOperations finds open operations.
func (s *JsonlSessionStorage) FindOpenOperations(lane string, limit int) ([]*session.OperationStartedRecord, error) {
	return s.state.FindOpenOperations(lane, limit), nil
}

// GetLog returns the log.
func (s *JsonlSessionStorage) GetLog(opts session.LogOptions) ([]*session.LogItem, error) {
	return s.state.GetLog(opts), nil
}

// GetName returns the name.
func (s *JsonlSessionStorage) GetName() (string, bool, error) {
	name, ok := s.state.GetName()
	return name, ok, nil
}

// SetName sets the name.
func (s *JsonlSessionStorage) SetName(name string) error {
	return s.enqueue(func() error {
		m := &session.SessionMutation{Kind: "fact", Seq: s.state.NextSequence(), Fact: "name", Name: name}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		return s.state.ApplyMutation(m)
	})
}

// GetLabel returns a label.
func (s *JsonlSessionStorage) GetLabel(id string) (string, bool, error) {
	label, ok := s.state.GetLabel(id)
	return label, ok, nil
}

// SetLabel sets a label.
func (s *JsonlSessionStorage) SetLabel(id string, label string) error {
	return s.enqueue(func() error {
		if err := s.state.ValidateTarget(id); err != nil {
			return err
		}
		m := &session.SessionMutation{Kind: "fact", Seq: s.state.NextSequence(), Fact: "label", TargetID: id, Label: label}
		if err := s.appendMutation(m); err != nil {
			return err
		}
		return s.state.ApplyMutation(m)
	})
}

// GetStats returns stats.
func (s *JsonlSessionStorage) GetStats() (session.SessionStats, error) {
	return s.state.GetStats(), nil
}

func (s *JsonlSessionStorage) enqueue(op func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return op()
}

func (s *JsonlSessionStorage) appendMutation(m *session.SessionMutation) error {
	_, err := FileResult(s.fs.AppendFile(s.metadata.Path, []byte(EncodeMutation(m))), "Failed to append session "+s.metadata.Path)
	return err
}
