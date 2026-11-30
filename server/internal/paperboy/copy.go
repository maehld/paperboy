package paperboy

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"

	"github.com/maehld/paperboy/server/internal/page"
)

// A copy writes a new page and every variant file of a page under a new name
// (ADR 0185). The page file keeps its title and its variants map, so the copy
// serves the same display types. The source stays unchanged.

// pageCopy is the body of a copy: the new page name and the hash of the page
// file the editor read (ADR 0066, 0185).
type pageCopy struct {
	Name string `json:"name"`
	Hash string `json:"hash"`
}

// copyAction is what the page editor needs to copy its page: the endpoint
// (ADR 0185). Only a page with a page file has one.
type copyAction struct {
	URL string `json:"url"`
}

// pageCopyAction is the copy endpoint of a page file. A variant has no copy of
// its own, because the page file and its variants travel as one set (ADR 0110,
// 0113).
func pageCopyAction(cfg *Config, name, label string) *copyAction {
	if label != "" {
		return nil
	}
	path, err := pageFilePath(cfg.Pages, name, "")
	if err != nil {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return &copyAction{URL: "/api/pages/" + url.PathEscape(name) + "/copy"}
}

// copyFiles writes every target from its source, after the same preflight a
// rename uses (ADR 0113): the source must be readable, the target must not
// exist and its directory must be writable. A failed preflight writes nothing.
// A write that fails late removes the files it already wrote, so a page never
// ends up half copied.
func copyFiles(copies []fileMove) error {
	for _, c := range copies {
		if err := checkMove(c); err != nil {
			return err
		}
	}
	done := make([]string, 0, len(copies))
	for _, c := range copies {
		data, err := os.ReadFile(c.from)
		if err != nil {
			removeCopies(done)
			return err
		}
		if err := writeAtomic(c.to, data); err != nil {
			removeCopies(done)
			return err
		}
		done = append(done, c.to)
	}
	return nil
}

// removeCopies undoes the files a failed copy already wrote. A file that cannot
// be removed stays and is logged.
func removeCopies(paths []string) {
	for i := len(paths) - 1; i >= 0; i-- {
		if err := os.Remove(paths[i]); err != nil {
			slog.Error("cannot undo a copy", "file", paths[i], "error", err)
		}
	}
}

// handleCopyPage writes a new page and every variant file of the source page
// under a new name (ADR 0185). The page file keeps its title and its variants
// map, so the copy serves the same display types through files of its own. The
// body carries the hash of the page file; a taken name refuses the whole copy
// before anything is written.
func (s *Server) handleCopyPage(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	old := r.PathValue("name")
	var body pageCopy
	if err := decodeBody(w, r, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	from, err := pageFilePath(cfg.Pages, old, "")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	to, err := pageFilePath(cfg.Pages, body.Name, "")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	if body.Name == old {
		writeAPIError(w, http.StatusBadRequest, "the new page name is the same as the old one")
		return
	}
	data, err := os.ReadFile(from)
	if errors.Is(err, fs.ErrNotExist) {
		writeAPIError(w, http.StatusNotFound, "there is no page %q; only its page file can be copied", old)
		return
	}
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	// The hash is required, so a copy always names the version it read. A save
	// or a hand edit between reading and copying answers 409.
	if body.Hash == "" {
		writeAPIError(w, http.StatusBadRequest, "hash missing; read the page before copying")
		return
	}
	if fileHash(data) != body.Hash {
		writeJSON(w, http.StatusConflict, conflictAnswer{
			Error: "the page changed on disk; read it again before copying",
			Hash:  fileHash(data),
		})
		return
	}
	// A page file that does not parse opens read-only in the editor, so the
	// server refuses it too instead of copying text it cannot vouch for
	// (ADR 0185).
	if _, err := page.Parse(bytes.NewReader(data)); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%s does not read as a page: %v", relativePath(cfg, from), err)
		return
	}
	// Any file of the new page name refuses the copy, also a variant file that
	// no page names. Otherwise the stray file would attach to the copy
	// (ADR 0185).
	if path, taken := pageNameFile(cfg.Pages, body.Name); taken {
		writeAPIError(w, http.StatusConflict, "%s already exists", relativePath(cfg, path))
		return
	}
	copies := []fileMove{{from: from, to: to}}
	variants, err := pageVariantFiles(cfg, old, body.Name)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	copies = append(copies, variants...)
	if err := copyFiles(copies); err != nil {
		writeAPIError(w, writeStatus(err), "%v", err)
		return
	}
	writeJSON(w, http.StatusOK, renameAnswer(cfg, body.Name, copies))
}

// pageNameFile returns the file of a page name, when any exists: the page file
// or a variant file, named or not (ADR 0185). A copy would adopt a stray file,
// so the name counts as taken.
func pageNameFile(dir, name string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries { // sorted by name
		if e.IsDir() {
			continue
		}
		if filePage, _, ok := pageFileParts(e.Name()); ok && filePage == name {
			return filepath.Join(dir, e.Name()), true
		}
	}
	return "", false
}

// pageVariantFiles lists the copy of every variant file that exists. The label
// stays, so the copied page file's variants map still names its files (ADR
// 0110, 0113). A variant that the map names but no file fills stays missing in
// the copy.
func pageVariantFiles(cfg *Config, old, name string) ([]fileMove, error) {
	entries, err := os.ReadDir(cfg.Pages)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var moves []fileMove
	for _, e := range entries { // sorted by name, so the copy is deterministic
		if e.IsDir() {
			continue
		}
		filePage, label, ok := pageFileParts(e.Name())
		if !ok || filePage != old || label == "" {
			continue
		}
		to, err := pageFilePath(cfg.Pages, name, label)
		if err != nil {
			return nil, err
		}
		moves = append(moves, fileMove{from: filepath.Join(cfg.Pages, e.Name()), to: to})
	}
	return moves, nil
}
