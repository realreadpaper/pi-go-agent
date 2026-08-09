package session

// SessionMutation is a mutation applied to session state.
type SessionMutation struct {
	Kind string `json:"kind"` // "entry" | "record" | "lane" | "fact"
	Seq  int    `json:"seq"`

	// entry
	Lane  string `json:"lane,omitempty"`
	Entry *Entry `json:"entry,omitempty"`

	// record
	Record *LaneRecord `json:"record,omitempty"`

	// lane
	LeafID string `json:"leafId,omitempty"`

	// fact
	Fact     string `json:"fact,omitempty"` // "name" | "label"
	Name     string `json:"name,omitempty"`
	TargetID string `json:"targetId,omitempty"`
	Label    string `json:"label,omitempty"`
}

// ForkOptions are options for forking a session.
type ForkOptions struct {
	Scope    string `json:"scope,omitempty"` // "branch" | "tree"
	EntryID  string `json:"entryId,omitempty"`
	Position string `json:"position,omitempty"` // "before" | "at"
}

// SessionState is the in-memory state of a session.
type SessionState struct {
	sequence      int
	usedIDs       map[string]bool
	entries       []*Entry
	entriesByID   map[string]*Entry
	records       []*LaneRecord
	openOpsByLane map[string]map[string]*OperationStartedRecord
	lanes         map[string]string // lane -> leafID ("" = null)
	log           []*LogItem
	stats         SessionStats
	name          string
	hasName       bool
	labels        map[string]string
}

// NewSessionState creates a SessionState.
func NewSessionState() *SessionState {
	return &SessionState{
		usedIDs:       map[string]bool{},
		entriesByID:   map[string]*Entry{},
		openOpsByLane: map[string]map[string]*OperationStartedRecord{},
		lanes:         map[string]string{"main": ""},
		labels:        map[string]string{},
	}
}

// NextSequence returns the next sequence number.
func (s *SessionState) NextSequence() int { return s.sequence + 1 }

// GetLanes returns lane pointers.
func (s *SessionState) GetLanes() []LanePointer {
	var out []LanePointer
	for lane, leaf := range s.lanes {
		out = append(out, LanePointer{Lane: lane, LeafID: leaf})
	}
	return out
}

// RequireLane returns the lane's leaf, or an error if the lane does not exist.
func (s *SessionState) RequireLane(lane string) (string, error) {
	leaf, ok := s.lanes[lane]
	if !ok {
		return "", NewSessionError(SessionErrorInvalidLane, "Lane not found: "+lane, nil)
	}
	return leaf, nil
}

// ValidateNewLane checks that a lane does not already exist.
func (s *SessionState) ValidateNewLane(lane string) error {
	if _, ok := s.lanes[lane]; ok {
		return NewSessionError(SessionErrorAlreadyExists, "Lane already exists: "+lane, nil)
	}
	return nil
}

// ValidateTarget checks that a target entry exists.
func (s *SessionState) ValidateTarget(targetID string) error {
	if targetID != "" {
		if _, ok := s.entriesByID[targetID]; !ok {
			return NewSessionError(SessionErrorNotFound, "Entry not found: "+targetID, nil)
		}
	}
	return nil
}

// ValidateUnusedID checks that an id is unused.
func (s *SessionState) ValidateUnusedID(id string) error {
	if s.usedIDs[id] {
		return NewSessionError(SessionErrorAlreadyExists, "Session id already exists: "+id, nil)
	}
	return nil
}

// ApplyMutation applies a mutation to the state.
func (s *SessionState) ApplyMutation(m *SessionMutation) error {
	var seq int
	switch m.Kind {
	case "entry":
		seq = m.Entry.Seq
	case "record":
		seq = m.Record.Seq
	default:
		seq = m.Seq
	}
	if seq != s.sequence+1 {
		return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: has non-consecutive seq", nil)
	}

	switch m.Kind {
	case "entry":
		if s.usedIDs[m.Entry.ID] {
			return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: contains duplicate id "+m.Entry.ID, nil)
		}
		if m.Lane != "" {
			leaf, ok := s.lanes[m.Lane]
			if !ok {
				return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: references missing lane "+m.Lane, nil)
			}
			if m.Entry.ParentID != leaf {
				return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: does not chain to the lane leaf", nil)
			}
		}
		if m.Entry.ParentID != "" {
			if _, ok := s.entriesByID[m.Entry.ParentID]; !ok {
				return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: references missing parent "+m.Entry.ParentID, nil)
			}
		}
		s.sequence = seq
		s.usedIDs[m.Entry.ID] = true
		s.entries = append(s.entries, m.Entry)
		s.entriesByID[m.Entry.ID] = m.Entry
		if m.Lane != "" {
			s.lanes[m.Lane] = m.Entry.ID
		}
		s.log = append(s.log, &LogItem{Kind: "entry", Seq: seq, Entry: m.Entry})
		if m.Entry.Type == "message" {
			s.stats.MessageCount++
		}
	case "record":
		if _, ok := s.lanes[m.Record.Lane]; !ok {
			return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: references missing lane "+m.Record.Lane, nil)
		}
		if s.usedIDs[m.Record.ID] {
			return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: contains duplicate id "+m.Record.ID, nil)
		}
		s.sequence = seq
		s.usedIDs[m.Record.ID] = true
		s.records = append(s.records, m.Record)
		if m.Record.Type == "operation_started" {
			ops, ok := s.openOpsByLane[m.Record.Lane]
			if !ok {
				ops = map[string]*OperationStartedRecord{}
				s.openOpsByLane[m.Record.Lane] = ops
			}
			ops[m.Record.ID] = &OperationStartedRecord{
				RecordBase:   m.Record.RecordBase,
				Type:         m.Record.Type,
				SourceLeafID: m.Record.SourceLeafID,
				Intent:       m.Record.Intent,
			}
		} else if m.Record.Type == "operation_finished" {
			if ops, ok := s.openOpsByLane[m.Record.Lane]; ok {
				delete(ops, m.Record.RunID)
			}
		}
		s.log = append(s.log, &LogItem{Kind: "record", Seq: seq, Record: m.Record})
		if m.Record.Type == "usage" {
			s.stats.CachedTokens += m.Record.Usage.CacheRead
			s.stats.UncachedTokens += m.Record.Usage.Input + m.Record.Usage.CacheWrite
			s.stats.TotalTokens += m.Record.Usage.TotalTokens
			s.stats.CostTotal += m.Record.Usage.Cost.Total
		}
	case "lane":
		if m.LeafID != "" {
			if _, ok := s.entriesByID[m.LeafID]; !ok {
				return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: references missing lane target "+m.LeafID, nil)
			}
		}
		s.sequence = seq
		s.lanes[m.Lane] = m.LeafID
		s.log = append(s.log, &LogItem{Kind: "lane", Seq: seq, Lane: m.Lane, LeafID: m.LeafID})
	case "fact":
		if m.Fact == "label" {
			if _, ok := s.entriesByID[m.TargetID]; !ok {
				return NewSessionError(SessionErrorInvalidEntry, "Invalid session mutation: references missing label target "+m.TargetID, nil)
			}
		}
		s.sequence = seq
		if m.Fact == "name" {
			s.name = m.Name
			s.hasName = true
			s.log = append(s.log, &LogItem{Kind: "fact", Seq: seq, Fact: "name", Name: m.Name})
		} else {
			if m.Label == "" {
				delete(s.labels, m.TargetID)
			} else {
				s.labels[m.TargetID] = m.Label
			}
			s.log = append(s.log, &LogItem{Kind: "fact", Seq: seq, Fact: "label", TargetID: m.TargetID, Label: m.Label})
		}
	}
	return nil
}

// GetEntry returns an entry by id.
func (s *SessionState) GetEntry(id string) *Entry {
	return s.entriesByID[id]
}

// FindEntries finds entries matching a query.
func (s *SessionState) FindEntries(q EntryQuery) []*Entry {
	var results []*Entry
	for _, entry := range orderedEntries(s.entries, q.Order) {
		if !matchesEntryQuery(entry, q) {
			continue
		}
		results = append(results, entry)
		if q.Limit > 0 && len(results) >= q.Limit {
			break
		}
	}
	return results
}

// FindEntriesOnBranch finds entries on a branch.
func (s *SessionState) FindEntriesOnBranch(q EntryQuery, bounds BranchBounds, start string) []*Entry {
	var results []*Entry
	path := s.walkToRoot(start, bounds)
	if q.Order == EntryOrderOldestFirst {
		// reverse
		for i := len(path) - 1; i >= 0; i-- {
			entry := path[i]
			if matchesEntryQuery(entry, q) {
				results = append(results, entry)
			}
			if q.Limit > 0 && len(results) >= q.Limit {
				break
			}
		}
	} else {
		for _, entry := range path {
			if matchesEntryQuery(entry, q) {
				results = append(results, entry)
			}
			if q.Limit > 0 && len(results) >= q.Limit {
				break
			}
		}
	}
	return results
}

// FindRecords finds records matching a query.
func (s *SessionState) FindRecords(q RecordQuery) []*LaneRecord {
	var results []*LaneRecord
	for _, record := range orderedRecords(s.records, q.Order) {
		if !matchesRecordQuery(record, q) {
			continue
		}
		results = append(results, record)
		if q.Limit > 0 && len(results) >= q.Limit {
			break
		}
	}
	return results
}

// FindOpenOperations returns open operations for a lane.
func (s *SessionState) FindOpenOperations(lane string, limit int) []*OperationStartedRecord {
	ops, ok := s.openOpsByLane[lane]
	if !ok {
		return nil
	}
	var out []*OperationStartedRecord
	for _, op := range ops {
		out = append(out, op)
	}
	// reverse
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// GetLog returns the log.
func (s *SessionState) GetLog(opts LogOptions) []*LogItem {
	var results []*LogItem
	for _, item := range s.log {
		if opts.AfterSeq > 0 && item.Seq <= opts.AfterSeq {
			continue
		}
		results = append(results, item)
		if opts.Limit > 0 && len(results) >= opts.Limit {
			break
		}
	}
	return results
}

// GetName returns the session name.
func (s *SessionState) GetName() (string, bool) { return s.name, s.hasName }

// GetLabel returns a label.
func (s *SessionState) GetLabel(id string) (string, bool) {
	label, ok := s.labels[id]
	return label, ok
}

// GetStats returns session stats.
func (s *SessionState) GetStats() SessionStats { return s.stats }

// CreateForkMutations creates mutations for forking.
func (s *SessionState) CreateForkMutations(opts ForkOptions) []*SessionMutation {
	var copiedEntries []*Entry
	var forkLanes []LanePointer
	if opts.Scope == "tree" {
		copiedEntries = s.FindEntries(EntryQuery{Order: EntryOrderOldestFirst})
		forkLanes = s.GetLanes()
	} else {
		selectedEntryID := opts.EntryID
		if selectedEntryID == "" {
			selectedEntryID = s.lanes["main"]
		}
		targetID := ""
		if selectedEntryID != "" {
			entry, ok := s.entriesByID[selectedEntryID]
			if !ok || entry.Type != "message" {
				return nil
			}
			position := opts.Position
			if position == "" {
				if opts.EntryID == "" {
					position = "at"
				} else {
					position = "before"
				}
			}
			if position == "at" {
				targetID = entry.ID
			} else {
				targetID = entry.ParentID
			}
		}
		if targetID == "" {
			copiedEntries = nil
		} else {
			copiedEntries = s.FindEntriesOnBranch(EntryQuery{Order: EntryOrderOldestFirst}, BranchBounds{}, targetID)
		}
		forkLanes = []LanePointer{{Lane: "main", LeafID: targetID}}
	}

	var mutations []*SessionMutation
	sequence := 1
	for _, sourceEntry := range copiedEntries {
		clone := *sourceEntry
		clone.Seq = sequence
		mutations = append(mutations, &SessionMutation{Kind: "entry", Entry: &clone})
		sequence++
	}
	for _, pointer := range forkLanes {
		mutations = append(mutations, &SessionMutation{Kind: "lane", Seq: sequence, Lane: pointer.Lane, LeafID: pointer.LeafID})
		sequence++
	}
	if s.hasName {
		mutations = append(mutations, &SessionMutation{Kind: "fact", Seq: sequence, Fact: "name", Name: s.name})
		sequence++
	}
	for _, entry := range copiedEntries {
		if label, ok := s.labels[entry.ID]; ok {
			mutations = append(mutations, &SessionMutation{Kind: "fact", Seq: sequence, Fact: "label", TargetID: entry.ID, Label: label})
			sequence++
		}
	}
	return mutations
}

func (s *SessionState) walkToRoot(start string, bounds BranchBounds) []*Entry {
	if start == "" {
		return nil
	}
	visited := map[string]bool{}
	var path []*Entry
	current, ok := s.entriesByID[start]
	if !ok {
		return nil
	}
	for current != nil {
		if visited[current.ID] {
			return nil
		}
		visited[current.ID] = true
		path = append(path, current)
		if current.ID == bounds.StopAtID || current.Type == bounds.StopAtType || current.ParentID == "" {
			break
		}
		parent, ok := s.entriesByID[current.ParentID]
		if !ok {
			return nil
		}
		current = parent
	}
	return path
}

func orderedEntries(items []*Entry, order EntryOrder) []*Entry {
	if order == EntryOrderOldestFirst {
		return items
	}
	out := make([]*Entry, len(items))
	for i, item := range items {
		out[len(items)-1-i] = item
	}
	return out
}

func orderedRecords(items []*LaneRecord, order EntryOrder) []*LaneRecord {
	if order == EntryOrderOldestFirst {
		return items
	}
	out := make([]*LaneRecord, len(items))
	for i, item := range items {
		out[len(items)-1-i] = item
	}
	return out
}

func matchesEntryQuery(entry *Entry, q EntryQuery) bool {
	if q.Type != "" && entry.Type != q.Type {
		return false
	}
	if q.CustomType != "" && (entry.Type != "custom" || entry.CustomType != q.CustomType) {
		return false
	}
	if q.Cursor != nil {
		if q.Order == EntryOrderOldestFirst {
			if entry.Seq <= q.Cursor.AfterSeq {
				return false
			}
		} else {
			if entry.Seq >= q.Cursor.AfterSeq {
				return false
			}
		}
	}
	return true
}

func matchesRecordQuery(record *LaneRecord, q RecordQuery) bool {
	if q.Lane != "" && record.Lane != q.Lane {
		return false
	}
	if q.Type != "" && record.Type != q.Type {
		return false
	}
	if q.RunID != "" {
		if record.Type == "operation_started" {
			if record.ID != q.RunID {
				return false
			}
		} else if record.RunID != q.RunID {
			return false
		}
	}
	if q.OperationKind != "" && (record.Type != "operation_started" || record.Intent.Kind != q.OperationKind) {
		return false
	}
	if q.AfterSeq > 0 && record.Seq <= q.AfterSeq {
		return false
	}
	return true
}
