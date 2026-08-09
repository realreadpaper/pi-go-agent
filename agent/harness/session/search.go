package session

import (
	"encoding/json"
	"strings"
	"time"
)

// SessionSearchOptions are options for searching sessions.
type SessionSearchOptions struct {
	Text string
	Cwd  string
}

// SessionSearchHit is a search hit.
type SessionSearchHit struct {
	Metadata  SessionMetadata
	EntryID   string
	Timestamp string
	Snippet   string
}

// SessionSearch searches sessions.
type SessionSearch interface {
	Search(options SessionSearchOptions) ([]SessionSearchHit, error)
}

// ScanningSessionSearchSource is the source for a scanning search.
type ScanningSessionSearchSource interface {
	List() ([]SessionMetadata, error)
	Open(metadata SessionMetadata) (*Session, error)
}

// ScanningSessionSearch scans all sessions for matching text.
type ScanningSessionSearch struct {
	source ScanningSessionSearchSource
}

// NewScanningSessionSearch creates a scanning search.
func NewScanningSessionSearch(source ScanningSessionSearchSource) *ScanningSessionSearch {
	return &ScanningSessionSearch{source: source}
}

// Search searches sessions.
func (s *ScanningSessionSearch) Search(options SessionSearchOptions) ([]SessionSearchHit, error) {
	normalizedText := strings.ToLower(strings.TrimSpace(options.Text))
	if normalizedText == "" {
		return nil, nil
	}
	var hits []SessionSearchHit
	metadatas, err := s.source.List()
	if err != nil {
		return nil, err
	}
	for _, metadata := range metadatas {
		if options.Cwd != "" {
			// Skip cwd filtering for generic metadata (no cwd field).
		}
		sess, err := s.source.Open(metadata)
		if err != nil {
			continue
		}
		entries, err := sess.FindEntries(EntryQuery{Order: EntryOrderOldestFirst})
		if err != nil {
			continue
		}
		for _, entry := range entries {
			payload, _ := json.Marshal(entry)
			if !strings.Contains(strings.ToLower(string(payload)), normalizedText) {
				continue
			}
			hits = append(hits, SessionSearchHit{
				Metadata: metadata, EntryID: entry.ID, Timestamp: time.UnixMilli(entry.Timestamp).UTC().Format(time.RFC3339), Snippet: string(payload),
			})
		}
	}
	return hits, nil
}
