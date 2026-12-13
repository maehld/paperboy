package render

import (
	_ "embed"
	"image"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// notoEmojiTTF is Noto Emoji Regular at weight 400, the monochrome fallback
// for runes the Go fonts do not carry. Its licence is in notoemoji-OFL.txt.
//
//go:embed notoemoji.ttf
var notoEmojiTTF []byte

// The kinds of face that hasGlyph asks about.
const (
	faceRegular = iota
	faceBold
	faceEmoji
)

type glyphKey struct {
	kind uint8
	r    rune
}

// glyphCache remembers the cmap lookup of a rune, because Clean and the
// fallback face ask for the same runes on every page.
var glyphCache sync.Map

// hasGlyph reports whether the chosen face maps r to a real glyph. Glyph 0 is
// the .notdef box and counts as missing.
func hasGlyph(kind uint8, r rune) bool {
	key := glyphKey{kind: kind, r: r}
	if v, ok := glyphCache.Load(key); ok {
		return v.(bool)
	}
	loadFonts()
	f := fonts.regular
	switch kind {
	case faceBold:
		f = fonts.bold
	case faceEmoji:
		f = fonts.emoji
	}
	idx, err := f.GlyphIndex(nil, r)
	ok := err == nil && idx != 0
	glyphCache.Store(key, ok)
	return ok
}

// hasAnyGlyph reports whether one of the proportional faces can draw r.
func hasAnyGlyph(r rune) bool {
	return hasGlyph(faceRegular, r) || hasGlyph(faceBold, r) || hasGlyph(faceEmoji, r)
}

// fallbackFace draws with the Go face first and with Noto Emoji for a rune the
// Go face lacks. Both faces are cached and safe for concurrent use.
type fallbackFace struct {
	primary *lockedFace
	emoji   *lockedFace
}

func (f *fallbackFace) Close() error { return nil }

func (f *fallbackFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	dr, mask, maskp, advance, ok := f.primary.Glyph(dot, r)
	if ok || !hasGlyph(faceEmoji, r) {
		return dr, mask, maskp, advance, ok
	}
	return f.emoji.Glyph(dot, r)
}

func (f *fallbackFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.primary.GlyphBounds(r)
	if ok || !hasGlyph(faceEmoji, r) {
		return b, a, ok
	}
	return f.emoji.GlyphBounds(r)
}

func (f *fallbackFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	a, ok := f.primary.GlyphAdvance(r)
	if ok || !hasGlyph(faceEmoji, r) {
		return a, ok
	}
	return f.emoji.GlyphAdvance(r)
}

func (f *fallbackFace) Kern(r0, r1 rune) fixed.Int26_6 { return f.primary.Kern(r0, r1) }

func (f *fallbackFace) Metrics() font.Metrics { return f.primary.Metrics() }

// Clean removes emoji that the proportional faces cannot draw. It returns the
// text and whether it changed.
//
// A single emoji stays when one of the embedded faces has a glyph for it. A
// variation selector or a skin-tone modifier is dropped, so 👍🏽 becomes 👍.
// A ZWJ sequence, a keycap, a tag flag and a flag of two regional indicators
// are removed, because the drawer has no shaping. Other text stays, even when
// no face has a glyph for it.
func Clean(s string) (string, bool) {
	if s == "" {
		return s, false
	}
	loadFonts()
	var b strings.Builder
	b.Grow(len(s))
	changed, dropped := false, false
	last := rune(-1)
	for i := 0; i < len(s); {
		if !isEmojiStart(s, i) {
			r, size := utf8.DecodeRuneInString(s[i:])
			b.WriteString(s[i : i+size])
			last = r
			i += size
			continue
		}
		end, c := scanEmoji(s, i)
		if c.keep() {
			b.WriteString(string(c.base))
			last = c.base
			if end != i+utf8.RuneLen(c.base) {
				changed = true
			}
		} else {
			dropped = true
			changed = true
			// Keep two words apart when the emoji sat between them.
			if isWord(last) {
				if next, ok := runeAt(s, end); ok && isWord(next) {
					b.WriteByte(' ')
					last = ' '
				}
			}
		}
		i = end
	}
	out := b.String()
	if dropped {
		out = tidySpaces(out)
	}
	return out, changed || out != s
}

// emojiCluster describes one emoji sequence.
type emojiCluster struct {
	base      rune
	component bool
	modifier  bool
	zwj       bool
	keycap    bool
	tag       bool
	flag      bool
}

// keep reports whether the cluster can be drawn as one emoji glyph.
func (c emojiCluster) keep() bool {
	if c.component || c.zwj || c.keycap || c.tag || c.flag {
		return false
	}
	return hasAnyGlyph(c.base)
}

// isEmojiStart reports whether an emoji sequence starts at i.
func isEmojiStart(s string, i int) bool {
	r, size := utf8.DecodeRuneInString(s[i:])
	if isPictograph(r) || isRegional(r) || isModifier(r) || isTag(r) || isVariation(r) || r == zwj || r == keycap {
		return true
	}
	if !isKeycapBase(r) {
		return false
	}
	j := i + size
	if r2, sz2, ok := decodeAt(s, j); ok && isVariation(r2) {
		j += sz2
	}
	r2, ok := runeAt(s, j)
	return ok && r2 == keycap
}

// scanEmoji returns the end of the emoji sequence at i and what it contains.
func scanEmoji(s string, i int) (int, emojiCluster) {
	r, size := utf8.DecodeRuneInString(s[i:])
	c := emojiCluster{base: r}
	i += size
	if isRegional(r) {
		if r2, ok := runeAt(s, i); ok && isRegional(r2) {
			c.flag = true
			return i + utf8.RuneLen(r2), c
		}
		c.component = true
		return i, c
	}
	if isModifier(r) || isTag(r) || isVariation(r) || r == zwj || r == keycap {
		c.component = true
		return i, c
	}
	for i < len(s) {
		r2, sz2 := utf8.DecodeRuneInString(s[i:])
		switch {
		case isVariation(r2):
			i += sz2
		case isModifier(r2):
			c.modifier = true
			i += sz2
		case r2 == keycap:
			c.keycap = true
			i += sz2
		case isTag(r2):
			c.tag = true
			i += sz2
		case r2 == zwj:
			c.zwj = true
			i += sz2
			r3, sz3, ok := decodeAt(s, i)
			if !ok {
				return i, c
			}
			if !isPictograph(r3) && !isRegional(r3) && !isModifier(r3) {
				return i, c
			}
			i += sz3
		default:
			return i, c
		}
	}
	return i, c
}

const (
	zwj     = 0x200D
	keycap  = 0x20E3
	vs15    = 0xFE0E
	vs16    = 0xFE0F
	riFirst = 0x1F1E6
	riLast  = 0x1F1FF
)

func isRegional(r rune) bool { return r >= riFirst && r <= riLast }

func isModifier(r rune) bool { return r >= 0x1F3FB && r <= 0x1F3FF }

func isTag(r rune) bool { return r >= 0xE0020 && r <= 0xE007F }

func isVariation(r rune) bool { return r == vs15 || r == vs16 }

func isKeycapBase(r rune) bool {
	return r == '#' || r == '*' || (r >= '0' && r <= '9')
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func runeAt(s string, i int) (rune, bool) {
	if i >= len(s) {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r, true
}

func decodeAt(s string, i int) (rune, int, bool) {
	if i >= len(s) {
		return 0, 0, false
	}
	r, size := utf8.DecodeRuneInString(s[i:])
	return r, size, true
}

// tidySpaces collapses the holes a removed emoji leaves: runs of spaces, a
// leading or trailing space, and a space before punctuation.
func tidySpaces(s string) string {
	out := strings.Join(strings.Fields(s), " ")
	var b strings.Builder
	b.Grow(len(out))
	for i, r := range out {
		if r == ' ' && i+1 < len(out) {
			if next, _ := utf8.DecodeRuneInString(out[i+1:]); strings.ContainsRune(",.;:!?)]}", next) {
				continue
			}
		}
		if r == ' ' && i > 0 {
			if prev, _ := utf8.DecodeLastRuneInString(out[:i]); strings.ContainsRune("([{", prev) {
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}
