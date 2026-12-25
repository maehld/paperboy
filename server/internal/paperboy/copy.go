package paperboy

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"

	"github.com/maehld/paperboy/server/internal/page"
)

// A copy writes a new page file under a new name (ADR 0185). The source stays
// unchanged.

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

// pageCopyAction is the copy endpoint of a page file (ADR 0185).
func pageCopyAction(cfg *Config, name string) *copyAction {
	path, err := pageFilePath(cfg.Pages, name)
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

// handleCopyPage writes a new page file under a new name (ADR 0185). The body
// carries the hash of the page file; a taken name refuses the copy before
// anything is written.
func (s *Server) handleCopyPage(w http.ResponseWriter, r *http.Request) {
	cfg := s.config()
	old := r.PathValue("name")
	var body pageCopy
	if err := decodeBody(w, r, &body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	from, err := pageFilePath(cfg.Pages, old)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "%v", err)
		return
	}
	to, err := pageFilePath(cfg.Pages, body.Name)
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
	if _, err := os.Stat(to); err == nil {
		writeAPIError(w, http.StatusConflict, "%s already exists", relativePath(cfg, to))
		return
	} else if !errors.Is(err, fs.ErrNotExist) {
		writeAPIError(w, http.StatusInternalServerError, "%v", err)
		return
	}
	copies := []fileMove{{from: from, to: to}}
	if err := copyFiles(copies); err != nil {
		writeAPIError(w, writeStatus(err), "%v", err)
		return
	}
	s.invalidatePagePreviews(cfg, body.Name)
	s.schedulePagePreviews(cfg, body.Name)
	writeJSON(w, http.StatusOK, renameAnswer(cfg, body.Name, copies))
}
