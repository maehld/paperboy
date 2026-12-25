package paperboy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/render"
	"github.com/maehld/paperboy/server/internal/page"
)

// Saved page previews are full-page renders shared by the expose view, the
// operator page list, the Next page dialog and the plan preview (ADR 0230,
// 0266). They live under cache/previews/<display type>/<page>.png for image
// pages and <page>.json for text pages and stay in a bounded memory cache after
// the first read. The rendered-page cache remains a separate, bounded cache of
// live device renders.
const (
	maxExposePreviews      = 32       // memory entries; the disk file stays
	maxExposePreviewFile   = 16 << 20 // bytes of one preview PNG
	maxExposePreviewPixels = 16 << 20 // decoded pixels of one preview
)

type exposePreviewTarget struct {
	profile string
	name    string
}

// savedTextPreview is the saved preview of one text page (ADR 0266).
type savedTextPreview struct {
	Lines []string `json:"lines"`
}

// exposePreviewPath returns the saved image preview file of one page, or empty
// without an instance directory.
func (s *Server) exposePreviewPath(profile, name string) string {
	if s.previewsDir == "" {
		return ""
	}
	return filepath.Join(s.previewsDir, profile, name+".png")
}

// textPreviewPath returns the saved text preview file of one page, or empty
// without an instance directory.
func (s *Server) textPreviewPath(profile, name string) string {
	if s.previewsDir == "" {
		return ""
	}
	return filepath.Join(s.previewsDir, profile, name+".json")
}

// savedPreviewPath returns the saved preview file of one page for its kind.
func (s *Server) savedPreviewPath(profile, name string, text bool) string {
	if text {
		return s.textPreviewPath(profile, name)
	}
	return s.exposePreviewPath(profile, name)
}

// exposePreviewFromRender builds the memory preview of one rendered page.
func exposePreviewFromRender(profile, name string, rp *renderedPage, levels int) exposePreview {
	if rp == nil || rp.rect.Empty() || len(rp.pix) == 0 {
		return exposePreview{}
	}
	palette := render.NewCanvas(1, 1, levels).Palette
	return exposePreview{
		img:    &image.Paletted{Pix: rp.pix, Stride: rp.rect.Dx(), Rect: rp.rect, Palette: palette},
		source: profile + "/" + name + "\x00" + rp.hash,
	}
}

// storeExposePreviewLocked inserts or touches one preview and drops the least
// recently used entry above the cap. Callers hold previewMu.
func (s *Server) storeExposePreviewLocked(key string, p exposePreview) {
	s.previewClock++
	p.used = s.previewClock
	if s.previews == nil {
		s.previews = map[string]exposePreview{}
	}
	s.previews[key] = p
	for len(s.previews) > maxExposePreviews {
		oldestKey := ""
		var oldest uint64
		for k, v := range s.previews {
			if oldestKey == "" || v.used < oldest {
				oldestKey, oldest = k, v.used
			}
		}
		delete(s.previews, oldestKey)
	}
}

// saveExposePreview updates the memory preview and writes the page PNG to
// cache/previews. The file is written only when the content changed.
func (s *Server) saveExposePreview(profile, name string, rp *renderedPage, levels int) {
	s.saveExposePreviewMode(profile, name, rp, levels, false, nil)
}

// saveExposePreviewIfUnchanged stores a refreshed preview only when check still
// holds under the preview write lock. A save or config change that overtakes a
// running render therefore leaves no stale preview behind (ADR 0266).
func (s *Server) saveExposePreviewIfUnchanged(profile, name string, rp *renderedPage, levels int, check func() bool) {
	s.saveExposePreviewMode(profile, name, rp, levels, true, check)
}

func (s *Server) saveExposePreviewMode(profile, name string, rp *renderedPage, levels int, force bool, check func() bool) {
	p := exposePreviewFromRender(profile, name, rp, levels)
	if p.img == nil {
		return
	}
	key := profile + "/" + name
	path := s.exposePreviewPath(profile, name)
	s.previewWriteMu.Lock()
	defer s.previewWriteMu.Unlock()
	if check != nil && !check() {
		return
	}
	s.previewMu.Lock()
	prev, seen := s.previews[key]
	s.storeExposePreviewLocked(key, p)
	s.previewMu.Unlock()
	if !force && seen && prev.source == p.source {
		// A shared device render of unchanged content still shows the preview
		// is fresh, so its freshness timestamp moves with the render (ADR 0266).
		if path != "" {
			now := time.Now()
			_ = os.Chtimes(path, now, now)
		}
		return
	}
	if path == "" || len(rp.data) == 0 {
		return
	}
	s.previewMu.Lock()
	current, ok := s.previews[key]
	s.previewMu.Unlock()
	if ok && current.source != p.source {
		return // a newer render reached memory while this write waited
	}
	if err := writeAtomic(path, rp.data); err != nil {
		slog.Debug("failed to store page preview", "profile", profile, "page", name, "error", err)
	}
}

// saveTextPreviewIfUnchanged writes text preview lines only when check holds
// under the preview write lock (ADR 0266).
func (s *Server) saveTextPreviewIfUnchanged(profile, name string, lines []string, check func() bool) error {
	return s.saveTextPreviewMode(profile, name, lines, check)
}

func (s *Server) saveTextPreviewMode(profile, name string, lines []string, check func() bool) error {
	path := s.textPreviewPath(profile, name)
	if path == "" {
		return errors.New("no preview directory")
	}
	data, err := json.Marshal(savedTextPreview{Lines: lines})
	if err != nil {
		return err
	}
	s.previewWriteMu.Lock()
	defer s.previewWriteMu.Unlock()
	if check != nil && !check() {
		return nil
	}
	return writeAtomic(path, data)
}

// loadTextPreview reads the saved preview lines of one text page.
func (s *Server) loadTextPreview(profile, name string) ([]string, bool) {
	path := s.textPreviewPath(profile, name)
	if path == "" {
		return nil, false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxExposePreviewFile {
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Debug("saved text preview unreadable", "profile", profile, "page", name, "error", err)
		}
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var saved savedTextPreview
	if err := json.Unmarshal(data, &saved); err != nil {
		slog.Debug("ignoring invalid text preview", "profile", profile, "page", name, "error", err)
		return nil, false
	}
	return saved.Lines, true
}

// previewFresh reports whether the saved preview file of one page is newer
// than its page and display type files and younger than preview_max_age
// (ADR 0266). now is the wall clock of the process, not the render clock.
func (s *Server) previewFresh(cfg *Config, profile, name string, now time.Time) bool {
	p, ok := cfg.Profiles[profile]
	if !ok {
		return false
	}
	path := s.savedPreviewPath(profile, name, p.text())
	if path == "" {
		return false
	}
	previewInfo, err := os.Stat(path)
	if err != nil || previewInfo.IsDir() || previewInfo.Size() == 0 || previewInfo.Size() > maxExposePreviewFile {
		return false
	}
	pagePath, err := page.PagePath(cfg.Pages, name)
	if err != nil {
		return false
	}
	pageInfo, err := os.Stat(pagePath)
	if err != nil || previewInfo.ModTime().Before(pageInfo.ModTime()) {
		return false
	}
	if displayPath, err := displayFilePath(cfg.DisplaysDir, profile); err == nil {
		if displayInfo, err := os.Stat(displayPath); err == nil && previewInfo.ModTime().Before(displayInfo.ModTime()) {
			return false
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	maxAge := time.Duration(cfg.PreviewMaxAge)
	if maxAge <= 0 {
		maxAge = defaultPreviewMaxAge
	}
	return now.Sub(previewInfo.ModTime()) <= maxAge
}

// validPreviewPNG checks the header of a saved image preview without decoding
// its pixels.
func validPreviewPNG(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	img, err := png.DecodeConfig(f)
	if err != nil || img.Width <= 0 || img.Height <= 0 {
		return false
	}
	return int64(img.Width)*int64(img.Height) <= maxExposePreviewPixels
}

// savedPreviewURL names the UI route that serves one saved preview.
func savedPreviewURL(profile, name string) string {
	return "/ui/previews/" + url.PathEscape(profile) + "/" + url.PathEscape(name)
}

// savedImagePreviewURL returns the saved preview URL of an image page when it
// is fresh. A missing or stale preview queues a background render.
func (s *Server) savedImagePreviewURL(cfg *Config, profile, name string) string {
	p, ok := cfg.Profiles[profile]
	if !ok || p.text() {
		return ""
	}
	if !s.previewFresh(cfg, profile, name, time.Now()) || !validPreviewPNG(s.exposePreviewPath(profile, name)) {
		s.queuePreviewRefresh(profile, name)
		return ""
	}
	return savedPreviewURL(profile, name)
}

// savedTextPagePreview returns the saved lines of a text page when the saved
// preview is fresh. A missing or stale preview queues a background render.
func (s *Server) savedTextPagePreview(cfg *Config, profile, name string) []string {
	p, ok := cfg.Profiles[profile]
	if !ok || !p.text() {
		return nil
	}
	if !s.previewFresh(cfg, profile, name, time.Now()) {
		s.queuePreviewRefresh(profile, name)
		return nil
	}
	lines, ok := s.loadTextPreview(profile, name)
	if !ok {
		s.queuePreviewRefresh(profile, name)
		return nil
	}
	return lines
}

// queuePreviewRefresh renders one preview in the background when none is
// pending for that page and display type (ADR 0266).
func (s *Server) queuePreviewRefresh(profile, name string) {
	if !s.running.Load() || !validName(profile) || !page.ValidName(name) {
		return
	}
	key := profile + "\x00" + name
	s.previewPendingMu.Lock()
	if s.previewPending == nil {
		s.previewPending = map[string]bool{}
	}
	if s.previewPending[key] {
		if s.previewAgain == nil {
			s.previewAgain = map[string]bool{}
		}
		s.previewAgain[key] = true
		s.previewPendingMu.Unlock()
		return
	}
	s.previewPending[key] = true
	s.previewPendingMu.Unlock()
	go func() {
		for {
			s.renderSavedPreview(s.config(), profile, name)
			s.previewPendingMu.Lock()
			if s.previewAgain[key] {
				delete(s.previewAgain, key)
				s.previewPendingMu.Unlock()
				continue
			}
			delete(s.previewPending, key)
			s.previewPendingMu.Unlock()
			return
		}
	}()
}

// previewStamp captures a source file's modification time and size.
type previewStamp struct {
	mod  time.Time
	size int64
}

func previewFileStamp(path string) (previewStamp, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return previewStamp{}, false
	}
	return previewStamp{mod: info.ModTime(), size: info.Size()}, true
}

// renderSavedPreview renders one page preview and stores it only when its page
// and display type files stayed unchanged during the render.
func (s *Server) renderSavedPreview(cfg *Config, profile, name string) {
	p, ok := cfg.Profiles[profile]
	if !ok {
		return
	}
	if err := s.fits(cfg, profile, name); err != nil {
		return
	}
	pagePath, err := page.PagePath(cfg.Pages, name)
	if err != nil {
		return
	}
	displayPath, err := displayFilePath(cfg.DisplaysDir, profile)
	if err != nil {
		return
	}
	pageBefore, ok := previewFileStamp(pagePath)
	if !ok {
		return
	}
	displayBefore, hasDisplay := previewFileStamp(displayPath)
	unchanged := func() bool {
		pageAfter, ok := previewFileStamp(pagePath)
		if !ok || pageAfter != pageBefore {
			return false
		}
		if !hasDisplay {
			return true
		}
		displayAfter, ok := previewFileStamp(displayPath)
		return ok && displayAfter == displayBefore
	}
	start := time.Now()
	if p.text() {
		text, err := s.renderText(cfg, profile, name, s.now(), pagePosition{index: 0, count: 1}, "", nil, "preview", nil)
		if err != nil {
			slog.Debug("saved text preview not rendered", "profile", profile, "page", name, "error", err)
			return
		}
		if !unchanged() {
			slog.Debug("saved text preview skipped after source change", "profile", profile, "page", name)
			return
		}
		if err := s.saveTextPreviewIfUnchanged(profile, name, text.Lines, unchanged); err != nil {
			slog.Debug("failed to store saved text preview", "profile", profile, "page", name, "error", err)
			return
		}
		slog.Debug("saved text preview warmed", "profile", profile, "page", name, "took", time.Since(start))
		return
	}
	rp, err := s.renderPage(cfg, profile, name, s.now(), pagePosition{index: 0, count: 1}, nil, "", "", "preview", nil)
	if err != nil {
		slog.Debug("saved preview not rendered", "profile", profile, "page", name, "error", err)
		return
	}
	if !unchanged() {
		slog.Debug("saved preview skipped after source change", "profile", profile, "page", name)
		return
	}
	s.saveExposePreviewIfUnchanged(profile, name, rp, p.Levels, unchanged)
	slog.Debug("saved preview warmed", "profile", profile, "page", name, "took", time.Since(start))
}

// invalidatePagePreviews drops the saved previews of one page for every
// configured display type (ADR 0266).
func (s *Server) invalidatePagePreviews(cfg *Config, name string) {
	if !page.ValidName(name) {
		return
	}
	profiles := sortedDisplays(cfg.Profiles)
	if s.previewsDir != "" {
		s.previewWriteMu.Lock()
		for _, profile := range profiles {
			os.Remove(s.exposePreviewPath(profile, name))
			os.Remove(s.textPreviewPath(profile, name))
		}
		s.previewWriteMu.Unlock()
	}
	s.previewMu.Lock()
	for _, profile := range profiles {
		delete(s.previews, profile+"/"+name)
	}
	s.previewMu.Unlock()
}

// invalidateProfilePreviews drops every saved preview of one display type,
// e.g. after its file changed or it was removed (ADR 0266).
func (s *Server) invalidateProfilePreviews(profile string) {
	if !validName(profile) {
		return
	}
	if s.previewsDir != "" {
		s.previewWriteMu.Lock()
		os.RemoveAll(filepath.Join(s.previewsDir, profile))
		s.previewWriteMu.Unlock()
	}
	prefix := profile + "/"
	s.previewMu.Lock()
	for key := range s.previews {
		if strings.HasPrefix(key, prefix) {
			delete(s.previews, key)
		}
	}
	s.previewMu.Unlock()
	s.exposeThumbMu.Lock()
	for key := range s.exposeThumbs {
		if strings.HasPrefix(key.source, prefix) {
			delete(s.exposeThumbs, key)
		}
	}
	s.exposeThumbMu.Unlock()
}

// schedulePagePreviews refreshes the saved previews of one page for every
// display type it fits, after a save or copy (ADR 0266).
func (s *Server) schedulePagePreviews(cfg *Config, name string) {
	for _, profile := range displayNames(cfg) {
		if s.fits(cfg, profile, name) == nil {
			s.queuePreviewRefresh(profile, name)
		}
	}
}

// scheduleProfilePreviews refreshes the saved previews of every page that fits
// one display type, after the display type changed (ADR 0266).
func (s *Server) scheduleProfilePreviews(cfg *Config, profile string) {
	if _, ok := cfg.Profiles[profile]; !ok {
		return
	}
	files, err := pageFiles(cfg.Pages)
	if err != nil {
		slog.Debug("page list for preview refresh failed", "error", err)
		return
	}
	for _, f := range files {
		if f.Error == "" && s.fits(cfg, profile, f.Name) == nil {
			s.queuePreviewRefresh(profile, f.Name)
		}
	}
}

// loadExposePreview returns the saved preview of one page, reading and
// decoding cache/previews on first use. A missing or broken file is ignored.
func (s *Server) loadExposePreview(profile, name string, levels int) exposePreview {
	key := profile + "/" + name
	s.previewMu.Lock()
	if p, ok := s.previews[key]; ok {
		s.storeExposePreviewLocked(key, p)
		s.previewMu.Unlock()
		return p
	}
	s.previewMu.Unlock()
	path := s.exposePreviewPath(profile, name)
	if path == "" {
		return exposePreview{}
	}
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Debug("expose preview unreadable", "profile", profile, "page", name, "error", err)
		}
		return exposePreview{}
	}
	if info.Size() > maxExposePreviewFile {
		slog.Debug("ignoring oversized page preview", "profile", profile, "page", name, "bytes", info.Size())
		return exposePreview{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Debug("expose preview unreadable", "profile", profile, "page", name, "error", err)
		}
		return exposePreview{}
	}
	cfgImage, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfgImage.Width <= 0 || cfgImage.Height <= 0 ||
		int64(cfgImage.Width)*int64(cfgImage.Height) > maxExposePreviewPixels {
		slog.Debug("ignoring invalid page preview", "profile", profile, "page", name, "error", err)
		return exposePreview{}
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		slog.Debug("ignoring invalid page preview", "profile", profile, "page", name, "error", err)
		return exposePreview{}
	}
	pal := canonicalExposePreview(img, levels)
	if pal == nil {
		return exposePreview{}
	}
	p := exposePreview{img: pal, source: key + "\x00" + hashBytes(data)}
	s.previewMu.Lock()
	if existing, ok := s.previews[key]; ok {
		s.storeExposePreviewLocked(key, existing)
		s.previewMu.Unlock()
		return existing
	}
	s.storeExposePreviewLocked(key, p)
	s.previewMu.Unlock()
	return p
}

// canonicalExposePreview normalizes a decoded preview to the palette of the
// display type, so the fast palette-index scaler of the expose view applies.
func canonicalExposePreview(img image.Image, levels int) image.Image {
	if img == nil || img.Bounds().Empty() {
		return nil
	}
	canonical := render.NewCanvas(1, 1, levels).Palette
	if pal, ok := img.(*image.Paletted); ok && samePalette(pal.Palette, canonical) {
		return pal
	}
	b := img.Bounds()
	out := render.NewCanvas(b.Dx(), b.Dy(), levels)
	stddraw.Draw(out, out.Rect, img, b.Min, stddraw.Src)
	return out
}

// samePalette reports whether two palettes map an index to the same color.
func samePalette(a, b color.Palette) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ar, ag, ab, aa := a[i].RGBA()
		br, bg, bb, ba := b[i].RGBA()
		if ar != br || ag != bg || ab != bb || aa != ba {
			return false
		}
	}
	return true
}

// exposePreviewTargets lists the saved preview targets: every page file with
// every configured display type of its kind and grid (ADR 0266).
func (s *Server) exposePreviewTargets(cfg *Config) []exposePreviewTarget {
	files, err := pageFiles(cfg.Pages)
	if err != nil {
		slog.Debug("page list for preview targets failed", "error", err)
		return nil
	}
	profiles := sortedDisplays(cfg.Profiles)
	var out []exposePreviewTarget
	for _, f := range files {
		if f.Error != "" {
			continue
		}
		for _, profile := range profiles {
			if s.fits(cfg, profile, f.Name) != nil {
				continue
			}
			out = append(out, exposePreviewTarget{profile: profile, name: f.Name})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].profile != out[j].profile {
			return out[i].profile < out[j].profile
		}
		return out[i].name < out[j].name
	})
	return out
}

// warmExposePreviews loads saved previews after startup, then composes every
// preview whose source file changed or whose saved file is older than
// preview_max_age, and saves it (ADR 0230, 0266). A failing page or plugin
// keeps the previous preview and never stops the pass.
func (s *Server) warmExposePreviews(ctx context.Context) {
	s.previewScanMu.Lock()
	defer s.previewScanMu.Unlock()
	cfg := s.config()
	targets := s.exposePreviewTargets(cfg)
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		p, ok := cfg.Profiles[t.profile]
		if !ok || p.text() {
			continue
		}
		s.loadExposePreview(t.profile, t.name, p.Levels)
	}
	now := time.Now()
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		p, ok := cfg.Profiles[t.profile]
		if !ok {
			continue
		}
		if s.previewFresh(cfg, t.profile, t.name, now) {
			if p.text() {
				if _, ok := s.loadTextPreview(t.profile, t.name); ok {
					continue
				}
			} else if s.loadExposePreview(t.profile, t.name, p.Levels).img != nil {
				continue
			}
		}
		s.renderSavedPreview(cfg, t.profile, t.name)
	}
}

// sharedExposeRender reports whether a rendered-page cache key is the shared
// header render of a page. Footer, device-scoped and message variants have
// other keys and leave the saved preview alone.
func sharedExposeRender(profile, name, key string) bool {
	prefix := profile + "/" + name
	return key == "" || key == prefix
}

// handleUIPreview serves one saved page preview to the operator UI: a PNG for
// image pages or plain text lines for text pages (ADR 0266). It never renders
// on the request; a missing or stale preview answers 404 and queues a refresh.
func (s *Server) handleUIPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	cfg := s.config()
	profile, name := r.PathValue("display"), r.PathValue("page")
	p, ok := cfg.Profiles[profile]
	if !ok || !page.ValidName(name) {
		http.NotFound(w, r)
		return
	}
	if !s.previewFresh(cfg, profile, name, time.Now()) {
		s.queuePreviewRefresh(profile, name)
		http.NotFound(w, r)
		return
	}
	if p.text() {
		lines, ok := s.loadTextPreview(profile, name)
		if !ok {
			s.queuePreviewRefresh(profile, name)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, strings.Join(lines, "\n")+"\n")
		return
	}
	path := s.exposePreviewPath(profile, name)
	if !validPreviewPNG(path) {
		s.queuePreviewRefresh(profile, name)
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > maxExposePreviewFile {
		s.queuePreviewRefresh(profile, name)
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
}
