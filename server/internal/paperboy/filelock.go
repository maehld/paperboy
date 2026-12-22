package paperboy

import (
	"path/filepath"
	"sort"
)

// lockFile serializes an editor change to one file. The lock covers the read,
// the hash check, the history write and the replacement, so two concurrent
// saves from the same base version let exactly one pass and the other gets
// 409 (ADR 0066, 0184). The caller must call the returned function.
func (s *Server) lockFile(path string) func() {
	return s.lockFiles(path)
}

// lockFiles takes the locks of several files in a stable order, so a caller
// that changes more than one file cannot deadlock with another edit. The
// caller must call the returned function.
func (s *Server) lockFiles(paths ...string) func() {
	unique := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		path = filepath.Clean(path)
		if !seen[path] {
			seen[path] = true
			unique = append(unique, path)
		}
	}
	sort.Strings(unique)
	unlocks := make([]func(), 0, len(unique))
	for _, path := range unique {
		unlocks = append(unlocks, s.lockFileKey(path))
	}
	return func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
}

// lockFileKey takes the refcounted mutex of one file path.
func (s *Server) lockFileKey(key string) func() {
	s.fileLocksMu.Lock()
	if s.fileLocks == nil {
		s.fileLocks = map[string]*stateLock{}
	}
	lock := s.fileLocks[key]
	if lock == nil {
		lock = &stateLock{}
		s.fileLocks[key] = lock
	}
	lock.refs++
	s.fileLocksMu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		s.fileLocksMu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(s.fileLocks, key)
		}
		s.fileLocksMu.Unlock()
	}
}
