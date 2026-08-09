package session

import (
	"encoding/json"
	"fmt"
	"time"
)

// SessionStorage is the storage interface for a session.
type SessionStorage interface {
	GetMetadata() (SessionMetadata, error)

	// Lanes
	GetLanes() ([]LanePointer, error)
	CreateLane(lane string, at string) error
	MoveLane(lane string, to string) error

	// Entries and Records
	AppendEntry(entry *ProvisionedEntry, lane string) (*Entry, error)
	AppendRecord(record *NewRecord) (*LaneRecord, error)

	// Reads
	GetEntry(id string) (*Entry, error)
	FindEntries(q EntryQuery) ([]*Entry, error)
	FindEntriesOnBranch(q EntryQuery, bounds BranchBounds, start string) ([]*Entry, error)
	FindRecords(q RecordQuery) ([]*LaneRecord, error)
	FindOpenOperations(lane string, limit int) ([]*OperationStartedRecord, error)
	GetLog(opts LogOptions) ([]*LogItem, error)

	// Global facts
	GetName() (string, bool, error)
	SetName(name string) error
	GetLabel(id string) (string, bool, error)
	SetLabel(id string, label string) error
	GetStats() (SessionStats, error)
}

// SessionTree is the tree view of a session.
type SessionTree interface {
	GetLeafID() (string, error)
	GetEntry(id string) (*Entry, error)
	GetStats() (SessionStats, error)
	GetName() (string, bool, error)
	SetName(name string) error
	GetLabel(targetID string) (string, bool, error)
	SetLabel(targetID string, label string) error
	FindEntries(q EntryQuery) ([]*Entry, error)
	FindEntry(q EntryQuery) (*Entry, error)
	FindEntriesOnBranch(q EntryQuery, bounds BranchBounds) ([]*Entry, error)
	FindEntryOnBranch(q EntryQuery, bounds BranchBounds) (*Entry, error)
	AppendMessage(message json.RawMessage) (string, error)
	AppendCustomEntry(customType string, data any) (string, error)
}

// Session is a session backed by a storage.
type Session struct {
	storage SessionStorage
	idGen   IdGenerator
}

// NewSession creates a Session.
func NewSession(storage SessionStorage, idGen IdGenerator) *Session {
	if idGen == nil {
		idGen = &uuidIDGenerator{}
	}
	return &Session{storage: storage, idGen: idGen}
}

// GetMetadata returns session metadata.
func (s *Session) GetMetadata() (SessionMetadata, error) {
	return s.storage.GetMetadata()
}

// View returns a tree view for a lane.
func (s *Session) View(lane string) SessionTree {
	if lane == "main" {
		return s
	}
	return &laneView{session: s, lane: lane}
}

// GetLeafID returns the main lane's leaf id.
func (s *Session) GetLeafID() (string, error) {
	return s.getLeafIDForLane("main")
}

// GetEntry returns an entry by id.
func (s *Session) GetEntry(id string) (*Entry, error) {
	return s.storage.GetEntry(id)
}

// GetStats returns session stats.
func (s *Session) GetStats() (SessionStats, error) {
	return s.storage.GetStats()
}

// GetName returns the session name.
func (s *Session) GetName() (string, bool, error) {
	return s.storage.GetName()
}

// SetName sets the session name.
func (s *Session) SetName(name string) error {
	return s.storage.SetName(name)
}

// GetLabel returns a label.
func (s *Session) GetLabel(targetID string) (string, bool, error) {
	return s.storage.GetLabel(targetID)
}

// SetLabel sets a label.
func (s *Session) SetLabel(targetID string, label string) error {
	return s.storage.SetLabel(targetID, label)
}

// FindEntries finds entries.
func (s *Session) FindEntries(q EntryQuery) ([]*Entry, error) {
	return s.storage.FindEntries(q)
}

// FindEntry finds a single entry.
func (s *Session) FindEntry(q EntryQuery) (*Entry, error) {
	entries, err := s.storage.FindEntries(q)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return entries[0], nil
}

// FindEntriesOnBranch finds entries on the main branch.
func (s *Session) FindEntriesOnBranch(q EntryQuery, bounds BranchBounds) ([]*Entry, error) {
	return s.queryBranchEntries("main", q, bounds)
}

// FindEntryOnBranch finds a single entry on the main branch.
func (s *Session) FindEntryOnBranch(q EntryQuery, bounds BranchBounds) (*Entry, error) {
	entries, err := s.queryBranchEntries("main", q, bounds)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return entries[0], nil
}

// AppendMessage appends a message to the main lane.
func (s *Session) AppendMessage(message json.RawMessage) (string, error) {
	return s.appendMessageToLane("main", message)
}

// AppendCustomEntry appends a custom entry to the main lane.
func (s *Session) AppendCustomEntry(customType string, data any) (string, error) {
	return s.appendCustomEntryToLane("main", customType, data)
}

// GetLanes returns lane pointers.
func (s *Session) GetLanes() ([]LanePointer, error) {
	return s.storage.GetLanes()
}

// CreateLane creates a lane.
func (s *Session) CreateLane(lane string, at string) error {
	return s.storage.CreateLane(lane, at)
}

// MoveLane moves a lane.
func (s *Session) MoveLane(lane string, to string) error {
	return s.storage.MoveLane(lane, to)
}

// AppendEntry appends an entry to a lane.
func (s *Session) AppendEntry(entry *ProvisionedEntry, lane string) (*Entry, error) {
	return s.storage.AppendEntry(entry, lane)
}

// AppendRecord appends a record.
func (s *Session) AppendRecord(record *NewRecord) (*LaneRecord, error) {
	return s.storage.AppendRecord(record)
}

// FindRecords finds records.
func (s *Session) FindRecords(q RecordQuery) ([]*LaneRecord, error) {
	return s.storage.FindRecords(q)
}

// FindOpenOperations finds open operations for a lane.
func (s *Session) FindOpenOperations(lane string, limit int) ([]*OperationStartedRecord, error) {
	return s.storage.FindOpenOperations(lane, limit)
}

// GetLog returns the log.
func (s *Session) GetLog(opts LogOptions) ([]*LogItem, error) {
	return s.storage.GetLog(opts)
}

func (s *Session) getLeafIDForLane(lane string) (string, error) {
	lanes, err := s.storage.GetLanes()
	if err != nil {
		return "", err
	}
	for _, p := range lanes {
		if p.Lane == lane {
			return p.LeafID, nil
		}
	}
	return "", NewSessionError(SessionErrorInvalidLane, "Lane not found: "+lane, nil)
}

func (s *Session) queryBranchEntries(lane string, q EntryQuery, bounds BranchBounds) ([]*Entry, error) {
	start := bounds.Start
	if start == "" {
		leaf, err := s.getLeafIDForLane(lane)
		if err != nil {
			return nil, err
		}
		start = leaf
	}
	if start == "" {
		return nil, nil
	}
	return s.storage.FindEntriesOnBranch(q, bounds, start)
}

func (s *Session) appendMessageToLane(lane string, message json.RawMessage) (string, error) {
	entry, err := s.storage.AppendEntry(&ProvisionedEntry{Type: "message", ID: s.idGen.Next(), Message: message}, lane)
	if err != nil {
		return "", err
	}
	return entry.ID, nil
}

func (s *Session) appendCustomEntryToLane(lane string, customType string, data any) (string, error) {
	entry, err := s.storage.AppendEntry(&ProvisionedEntry{Type: "custom", ID: s.idGen.Next(), CustomType: customType, Data: data}, lane)
	if err != nil {
		return "", err
	}
	return entry.ID, nil
}

type laneView struct {
	session *Session
	lane    string
}

func (v *laneView) GetLeafID() (string, error) { return v.session.getLeafIDForLane(v.lane) }
func (v *laneView) GetEntry(id string) (*Entry, error) {
	return v.session.storage.GetEntry(id)
}
func (v *laneView) GetStats() (SessionStats, error) { return v.session.storage.GetStats() }
func (v *laneView) GetName() (string, bool, error)  { return v.session.storage.GetName() }
func (v *laneView) SetName(name string) error       { return v.session.storage.SetName(name) }
func (v *laneView) GetLabel(targetID string) (string, bool, error) {
	return v.session.storage.GetLabel(targetID)
}
func (v *laneView) SetLabel(targetID string, label string) error {
	return v.session.storage.SetLabel(targetID, label)
}
func (v *laneView) FindEntries(q EntryQuery) ([]*Entry, error) {
	return v.session.storage.FindEntries(q)
}
func (v *laneView) FindEntry(q EntryQuery) (*Entry, error) {
	entries, err := v.session.storage.FindEntries(q)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return entries[0], nil
}
func (v *laneView) FindEntriesOnBranch(q EntryQuery, bounds BranchBounds) ([]*Entry, error) {
	return v.session.queryBranchEntries(v.lane, q, bounds)
}
func (v *laneView) FindEntryOnBranch(q EntryQuery, bounds BranchBounds) (*Entry, error) {
	entries, err := v.session.queryBranchEntries(v.lane, q, bounds)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, nil
	}
	return entries[0], nil
}
func (v *laneView) AppendMessage(message json.RawMessage) (string, error) {
	return v.session.appendMessageToLane(v.lane, message)
}
func (v *laneView) AppendCustomEntry(customType string, data any) (string, error) {
	return v.session.appendCustomEntryToLane(v.lane, customType, data)
}

type uuidIDGenerator struct{}

func (g *uuidIDGenerator) Next() string {
	return fmt.Sprintf("id-%d", time.Now().UnixNano())
}
