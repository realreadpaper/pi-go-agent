package jsonl

import (
	"regexp"
	"strings"
	"time"

	"github.com/earendil-works/pi/go/agent/harness"
	"github.com/earendil-works/pi/go/agent/harness/session"
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)

// JsonlSessionRepoOptions are options for the JSONL repo.
type JsonlSessionRepoOptions struct {
	Fs           JsonlSessionRepoFileSystem
	SessionsRoot string
}

// JsonlSessionCreateOptions are options for creating a JSONL session.
type JsonlSessionCreateOptions struct {
	ID              string
	ParentSessionID string
	Cwd             string
	Metadata        map[string]any
}

// JsonlSessionListOptions are options for listing JSONL sessions.
type JsonlSessionListOptions struct {
	Cwd string
}

// JsonlSessionRepo is a JSONL-backed SessionRepo.
type JsonlSessionRepo struct {
	fs            JsonlSessionRepoFileSystem
	sessionsRoot  string
	activeCreates map[string]bool
}

// NewJsonlSessionRepo creates a JSONL repo.
func NewJsonlSessionRepo(options JsonlSessionRepoOptions) *JsonlSessionRepo {
	return &JsonlSessionRepo{fs: options.Fs, sessionsRoot: options.SessionsRoot, activeCreates: map[string]bool{}}
}

// Create creates a session.
func (r *JsonlSessionRepo) Create(options JsonlSessionCreateOptions) (*session.Session, error) {
	id, cwd, err := r.resolveCreateDestination(options)
	if err != nil {
		return nil, err
	}
	return r.claimCreateDestination(id, cwd, func() (*session.Session, error) {
		header, path, err := r.prepareCreate(id, cwd, options)
		if err != nil {
			return nil, err
		}
		storage, err := Create(r.fs, path, header)
		if err != nil {
			return nil, err
		}
		return session.NewSession(storage, nil), nil
	})
}

// Open opens a session.
func (r *JsonlSessionRepo) Open(metadata JsonlSessionMetadata) (*session.Session, error) {
	storage, err := r.loadStorage(metadata)
	if err != nil {
		return nil, err
	}
	return session.NewSession(storage, nil), nil
}

// List lists sessions.
func (r *JsonlSessionRepo) List(options JsonlSessionListOptions) ([]JsonlSessionMetadata, error) {
	return r.listDirect(options)
}

// Delete deletes a session.
func (r *JsonlSessionRepo) Delete(metadata JsonlSessionMetadata) error {
	_, err := FileResult(r.fs.Remove(metadata.Path, &harness.RemoveOptions{Force: true}), "Failed to delete session "+metadata.Path)
	return err
}

// Fork forks a session.
func (r *JsonlSessionRepo) Fork(source JsonlSessionMetadata, options JsonlSessionCreateOptions, forkOpts session.ForkOptions) (*session.Session, error) {
	sourceStorage, err := r.loadStorage(source)
	if err != nil {
		return nil, err
	}
	createOptions := options
	if createOptions.ParentSessionID == "" {
		createOptions.ParentSessionID = source.ID
	}
	id, cwd, err := r.resolveCreateDestination(createOptions)
	if err != nil {
		return nil, err
	}
	return r.claimCreateDestination(id, cwd, func() (*session.Session, error) {
		header, path, err := r.prepareCreate(id, cwd, createOptions)
		if err != nil {
			return nil, err
		}
		// Build fork mutations and write them.
		mutations := sourceStorage.state.CreateForkMutations(forkOpts)
		if _, err := FileResult(r.fs.WriteFile(path, []byte(EncodeHeader(header))), "Failed to initialize session "+path); err != nil {
			return nil, err
		}
		for _, m := range mutations {
			if _, err := FileResult(r.fs.AppendFile(path, []byte(EncodeMutation(m))), "Failed to append session "+path); err != nil {
				return nil, err
			}
		}
		storage, err := Load(r.fs, path)
		if err != nil {
			return nil, err
		}
		return session.NewSession(storage, nil), nil
	})
}

func (r *JsonlSessionRepo) loadStorage(metadata JsonlSessionMetadata) (*JsonlSessionStorage, error) {
	exists, err := FileResult(r.fs.Exists(metadata.Path), "Failed to check session "+metadata.Path)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, session.NewSessionError(session.SessionErrorNotFound, "Session not found: "+metadata.ID, nil)
	}
	storage, err := Load(r.fs, metadata.Path)
	if err != nil {
		return nil, err
	}
	loaded, _ := storage.GetMetadata()
	if loaded.ID != metadata.ID {
		return nil, session.NewSessionError(session.SessionErrorInvalidEntry, "Session id does not match header: "+metadata.ID, nil)
	}
	return storage, nil
}

func (r *JsonlSessionRepo) resolveCreateDestination(options JsonlSessionCreateOptions) (string, string, error) {
	id := options.ID
	if id == "" {
		id = newID()
	}
	if !sessionIDPattern.MatchString(id) {
		return "", "", session.NewSessionError(session.SessionErrorInvalidPayload,
			"Session id must be non-empty, contain only alphanumeric characters, '-', '_', and '.', and start and end with an alphanumeric character", nil)
	}
	cwd, err := FileResult(r.fs.AbsolutePath(options.Cwd), "Failed to resolve session cwd "+options.Cwd)
	if err != nil {
		return "", "", err
	}
	return id, cwd, nil
}

func (r *JsonlSessionRepo) claimCreateDestination(id, cwd string, op func() (*session.Session, error)) (*session.Session, error) {
	key := cwd + "\x00" + id
	if r.activeCreates[key] {
		return nil, session.NewSessionError(session.SessionErrorAlreadyExists, "Session already exists: "+id, nil)
	}
	r.activeCreates[key] = true
	defer delete(r.activeCreates, key)
	return op()
}

func (r *JsonlSessionRepo) prepareCreate(id, cwd string, options JsonlSessionCreateOptions) (*JsonlV4Header, string, error) {
	if exists, err := r.sessionIDExists(id, cwd); err != nil {
		return nil, "", err
	} else if exists {
		return nil, "", session.NewSessionError(session.SessionErrorAlreadyExists, "Session already exists: "+id, nil)
	}
	createdAt := time.Now().UnixMilli()
	sessionDir := r.sessionDirectory(cwd)
	path, err := FileResult(r.fs.JoinPath([]string{sessionDir, sessionFileName(createdAt, id)}), "Failed to resolve path for session "+id)
	if err != nil {
		return nil, "", err
	}
	header := &JsonlV4Header{Kind: "header", Version: 4, ID: id, CreatedAt: createdAt, Cwd: cwd, ParentSessionID: options.ParentSessionID, Metadata: options.Metadata}
	if _, err := FileResult(r.fs.CreateDir(sessionDir, &harness.CreateDirOptions{Recursive: true}), "Failed to create sessions directory"); err != nil {
		return nil, "", err
	}
	return header, path, nil
}

func (r *JsonlSessionRepo) listDirect(options JsonlSessionListOptions) ([]JsonlSessionMetadata, error) {
	directories, err := r.sessionDirectories(options.Cwd)
	if err != nil {
		return nil, err
	}
	var metadata []JsonlSessionMetadata
	for _, dir := range directories {
		files, err := FileResult(r.fs.ListDir(dir), "Failed to list sessions directory "+dir)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if file.Kind == harness.FileKindDirectory || !strings.HasSuffix(file.Name, ".jsonl") {
				continue
			}
			lines, err := FileResult(r.fs.ReadTextLines(file.Path, &harness.ReadLinesOptions{MaxLines: 1}), "Failed to read session header "+file.Path)
			if err != nil {
				return nil, err
			}
			if len(lines) == 0 {
				continue
			}
			header, err := ParseHeader(lines[0])
			if err != nil {
				continue
			}
			metadata = append(metadata, MetadataFromHeader(header, file.Path, file.MtimeMs))
		}
	}
	// Sort by modifiedAt descending.
	for i := 1; i < len(metadata); i++ {
		for j := i; j > 0 && metadata[j].ModifiedAt > metadata[j-1].ModifiedAt; j-- {
			metadata[j], metadata[j-1] = metadata[j-1], metadata[j]
		}
	}
	return metadata, nil
}

func (r *JsonlSessionRepo) sessionIDExists(id, cwd string) (bool, error) {
	suffix := "_" + id + ".jsonl"
	dir := r.sessionDirectory(cwd)
	exists, err := FileResult(r.fs.Exists(dir), "Failed to check sessions directory "+dir)
	if err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	files, err := FileResult(r.fs.ListDir(dir), "Failed to list sessions directory "+dir)
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if f.Kind != harness.FileKindDirectory && strings.HasSuffix(f.Name, suffix) {
			return true, nil
		}
	}
	return false, nil
}

func (r *JsonlSessionRepo) sessionDirectories(cwd string) ([]string, error) {
	root, err := r.root()
	if err != nil {
		return nil, err
	}
	if cwd != "" {
		resolvedCwd, err := FileResult(r.fs.AbsolutePath(cwd), "Failed to resolve session cwd "+cwd)
		if err != nil {
			return nil, err
		}
		dir := r.sessionDirectory(resolvedCwd)
		exists, err := FileResult(r.fs.Exists(dir), "Failed to check sessions directory "+dir)
		if err != nil {
			return nil, err
		}
		if exists {
			return []string{dir}, nil
		}
		return nil, nil
	}
	exists, err := FileResult(r.fs.Exists(root), "Failed to check sessions directory "+root)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	entries, err := FileResult(r.fs.ListDir(root), "Failed to list sessions directory "+root)
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, e := range entries {
		if e.Kind == harness.FileKindDirectory || e.Kind == harness.FileKindSymlink {
			dirs = append(dirs, e.Path)
		}
	}
	return dirs, nil
}

func (r *JsonlSessionRepo) sessionDirectory(cwd string) string {
	root, _ := r.root()
	return root + "/" + sessionDirectoryName(cwd)
}

func (r *JsonlSessionRepo) root() (string, error) {
	return FileResult(r.fs.AbsolutePath(r.sessionsRoot), "Failed to resolve sessions root "+r.sessionsRoot)
}

func sessionDirectoryName(cwd string) string {
	name := strings.TrimLeft(cwd, "/\\")
	name = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(name)
	return "--" + name + "--"
}

func sessionFileName(createdAt int64, id string) string {
	ts := time.UnixMilli(createdAt).UTC().Format("2006-01-02T15-04-05.000")
	return ts + "_" + id + ".jsonl"
}

func newID() string {
	return "sess-" + time.Now().Format("20060102150405.000000000")
}
