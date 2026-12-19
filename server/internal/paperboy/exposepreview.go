package paperboy

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	stddraw "image/draw"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/maehld/paperboy/sdk/render"
)

// Expose previews are saved full-page renders of every image plan page, so the
// expose view can show a tile before a device requests the page (ADR 0230).
// They live under cache/previews/<display type>/<page>.png and stay in memory
// after the first read. The rendered-page cache remains a separate, bounded
// cache of live device renders.
type exposePreviewTarget struct {
	profile string
	name    string
}

// exposePreviewPath returns the saved preview file of one page, or empty
// without an instance directory.
func (s *Server) exposePreviewPath(profile, name string) string {
	if s.previewsDir == "" {
		return ""
	}
	return filepath.Join(s.previewsDir, profile, name+".png")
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

// saveExposePreview updates the memory preview and writes the page PNG to
// cache/previews. The file is written only when the content changed.
func (s *Server) saveExposePreview(profile, name string, rp *renderedPage, levels int) {
	p := exposePreviewFromRender(profile, name, rp, levels)
	if p.img == nil {
		return
	}
	key := profile + "/" + name
	s.previewMu.Lock()
	if s.previews == nil {
		s.previews = map[string]exposePreview{}
	}
	prev, seen := s.previews[key]
	s.previews[key] = p
	s.previewMu.Unlock()
	if seen && prev.source == p.source {
		return
	}
	path := s.exposePreviewPath(profile, name)
	if path == "" || len(rp.data) == 0 {
		return
	}
	if err := writeAtomic(path, rp.data); err != nil {
		slog.Warn("failed to store expose preview", "profile", profile, "page", name, "error", err)
	}
}

// loadExposePreview returns the saved preview of one page, reading and
// decoding cache/previews on first use. A missing or broken file is ignored.
func (s *Server) loadExposePreview(profile, name string, levels int) exposePreview {
	key := profile + "/" + name
	s.previewMu.Lock()
	if p, ok := s.previews[key]; ok {
		s.previewMu.Unlock()
		return p
	}
	s.previewMu.Unlock()
	path := s.exposePreviewPath(profile, name)
	if path == "" {
		return exposePreview{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Debug("expose preview unreadable", "profile", profile, "page", name, "error", err)
		}
		return exposePreview{}
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		slog.Debug("ignoring invalid expose preview", "profile", profile, "page", name, "error", err)
		return exposePreview{}
	}
	pal := canonicalExposePreview(img, levels)
	if pal == nil {
		return exposePreview{}
	}
	p := exposePreview{img: pal, source: key + "\x00" + hashBytes(data)}
	s.previewMu.Lock()
	if s.previews == nil {
		s.previews = map[string]exposePreview{}
	}
	if existing, ok := s.previews[key]; ok {
		s.previewMu.Unlock()
		return existing
	}
	s.previews[key] = p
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

// exposePreviewTargets lists the pages that can appear as expose tiles: every
// page of a plan that fits an image display type of a configured device. A
// page with visible: never is only a trigger target and never gets a tile.
func (s *Server) exposePreviewTargets(cfg *Config) []exposePreviewTarget {
	seen := map[string]bool{}
	var out []exposePreviewTarget
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if d.Plan == "" {
			continue
		}
		p, ok := cfg.Profiles[d.Profile]
		if !ok || p.text() {
			continue
		}
		pl, _ := s.plans.get(cfg.Plans, d.Plan, cfg.Timezone)
		if pl == nil {
			continue
		}
		for _, pg := range pl.Pages {
			if pg.Visible.Never {
				continue
			}
			key := d.Profile + "\x00" + pg.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			if err := s.fits(cfg, d.Profile, pg.Name); err != nil {
				continue
			}
			out = append(out, exposePreviewTarget{profile: d.Profile, name: pg.Name})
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
// expose page once in the background and saves it. A failing page or plugin
// keeps the previous preview and never stops the pass (ADR 0230).
func (s *Server) warmExposePreviews(ctx context.Context) {
	cfg := s.config()
	targets := s.exposePreviewTargets(cfg)
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		p, ok := cfg.Profiles[t.profile]
		if !ok {
			continue
		}
		s.loadExposePreview(t.profile, t.name, p.Levels)
	}
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		p, ok := cfg.Profiles[t.profile]
		if !ok || p.text() {
			continue
		}
		start := time.Now()
		rp, err := s.renderPage(cfg, t.profile, t.name, s.now(), pagePosition{index: 0, count: 1}, nil, "", "", "expose", nil)
		if err != nil {
			slog.Debug("expose preview not rendered", "profile", t.profile, "page", t.name, "error", err)
			continue
		}
		s.saveExposePreview(t.profile, t.name, rp, p.Levels)
		slog.Debug("expose preview warmed", "profile", t.profile, "page", t.name, "took", time.Since(start))
	}
}

// sharedExposeRender reports whether a rendered-page cache key is the shared
// render of a page, without a device, message or other variant.
func sharedExposeRender(profile, name, key string) bool {
	prefix := profile + "/" + name
	if key == "" {
		key = prefix
	}
	return key == prefix || key == prefix+"/footer"
}
