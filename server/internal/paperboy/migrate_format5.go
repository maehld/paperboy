package paperboy

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/maehld/paperboy/server/internal/atomicfile"
)

// Format 5 uses logical pixels and a display scale instead of points and ppi
// (ADR 0208). The conversion keeps the text pixels of every image display type
// and removes the point-based page style fields. It works on yaml.Node, so
// comments and ${VAR} survive.

// format5Conversion is the converted content of one config tree, keyed by a
// path relative to config/. Pages and Displays name the changed files in the
// migration report; Clamps name every converted factor that the accepted range
// shortened.
type format5Conversion struct {
	Files    map[string][]byte
	Pages    []string
	Displays []string
	Clamps   []string
}

// convertFormat5Config converts the display type and page files of one config
// tree in memory. It writes nothing, so a dry run can reuse it.
func convertFormat5Config(configDir string) (*format5Conversion, error) {
	conv := &format5Conversion{Files: map[string][]byte{}}
	if err := conv.addDisplays(filepath.Join(configDir, displaysDirName)); err != nil {
		return nil, err
	}
	if err := conv.addPages(filepath.Join(configDir, pagesDirName)); err != nil {
		return nil, err
	}
	return conv, nil
}

func (c *format5Conversion) addDisplays(dir string) error {
	names, err := displayFileNames(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, changed, clamp, err := convertDisplayFormat5(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !changed {
			continue
		}
		if clamp != nil {
			c.Clamps = append(c.Clamps, fmt.Sprintf("display type %s: text scale clamped from %g to %g",
				displayName(name), clamp.from, clamp.to))
		}
		rel := filepath.ToSlash(filepath.Join(displaysDirName, name))
		c.Files[rel] = out
		c.Displays = append(c.Displays, filepath.ToSlash(filepath.Join(configDirName, rel)))
	}
	return nil
}

func (c *format5Conversion) addPages(dir string) error {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".yaml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, changed, err := convertPageFormat5(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !changed {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(filepath.Join(pagesDirName, rel))
		c.Files[key] = out
		c.Pages = append(c.Pages, filepath.ToSlash(filepath.Join(configDirName, key)))
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// textScaleClamp names a converted factor that the accepted range shortened.
type textScaleClamp struct {
	from float64 // the rounded conversion before the clamp
	to   float64 // the factor the migration wrote
}

// convertDisplayFormat5 writes text_scale_new = (text_scale_old or 1) × ppi / 72
// for every image display type, also when the old file had no key. The factor
// is clamped to the accepted range of text_scale, because ppi accepts a wider
// range (ADR 0208). A text display stays untouched.
func convertDisplayFormat5(data []byte) ([]byte, bool, *textScaleClamp, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, false, nil, nil
	}
	root := doc.Content[0]
	kind := kindImage
	if node := mappingValue(root, "kind"); node != nil && !isNullNode(node) {
		if err := node.Decode(&kind); err != nil {
			return nil, false, nil, fmt.Errorf("kind: %w", err)
		}
	}
	switch kind {
	case kindText:
		return data, false, nil, nil
	case "", kindImage:
	default:
		return nil, false, nil, fmt.Errorf("kind %q: expected image or text", kind)
	}
	ppi := 0.0
	if node := mappingValue(root, "ppi"); node != nil && !isNullNode(node) {
		if err := node.Decode(&ppi); err != nil {
			return nil, false, nil, fmt.Errorf("ppi: %w", err)
		}
	}
	if !finiteNumber(ppi) {
		return nil, false, nil, errors.New("ppi: expected a finite number of pixels per inch")
	}
	if ppi <= 0 {
		return nil, false, nil, errors.New("ppi is missing; the migration cannot keep the text pixels of an image display type")
	}
	scale := 1.0
	if node := mappingValue(root, "text_scale"); node != nil && !isNullNode(node) {
		if err := node.Decode(&scale); err != nil {
			return nil, false, nil, fmt.Errorf("text_scale: %w", err)
		}
	}
	if !finiteNumber(scale) {
		return nil, false, nil, errors.New("text_scale: expected a finite factor")
	}
	if scale == 0 {
		// An absent or unset factor means the old default of 1.
		scale = 1
	}
	// Two decimals keep the old text pixels. 236 ppi at 1.0 becomes 3.28.
	converted := math.Round(scale*ppi/72*100) / 100
	clamped := min(max(converted, minTextScale), maxTextScale)
	var clamp *textScaleClamp
	if clamped != converted {
		clamp = &textScaleClamp{from: converted, to: clamped}
	}
	setMappingValue(root, "text_scale", "ppi", format5FloatNode(clamped))
	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, false, nil, err
	}
	return out, true, clamp, nil
}

// convertPageFormat5 removes the point-based page style fields. A positive
// numeric divider becomes true, a zero, negative or null divider is dropped,
// and an empty page style block goes. A cell style block goes completely,
// because cells no longer carry a style in format 5. A page without such a
// field stays byte for byte.
func convertPageFormat5(data []byte) ([]byte, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, false, nil
	}
	root := doc.Content[0]
	changed := cleanFormat5PageStyle(root)
	if cells := mappingValue(root, "cells"); cells != nil && cells.Kind == yaml.SequenceNode {
		for _, cell := range cells.Content {
			if cell.Kind == yaml.MappingNode && removeMappingKey(cell, "style") {
				changed = true
			}
		}
	}
	if !changed {
		return data, false, nil
	}
	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// cleanFormat5PageStyle converts the page style block and reports whether it
// changed.
func cleanFormat5PageStyle(m *yaml.Node) bool {
	style := mappingValue(m, "style")
	if style == nil || style.Kind != yaml.MappingNode {
		return false
	}
	changed := false
	for _, key := range []string{"text_size", "padding", "rule"} {
		if removeMappingKey(style, key) {
			changed = true
		}
	}
	if divider := mappingValue(style, "divider"); divider != nil && divider.Kind == yaml.ScalarNode {
		switch divider.Tag {
		case "!!int", "!!float":
			// Only a positive width drew lines. Zero and negative widths drew
			// none, and a boolean divider is already a format 5 value.
			var width float64
			if err := divider.Decode(&width); err == nil && width > 0 {
				divider.Tag = "!!bool"
				divider.Value = "true"
				divider.Style = 0
			} else {
				removeMappingKey(style, "divider")
			}
			changed = true
		case "!!null":
			removeMappingKey(style, "divider")
			changed = true
		}
	}
	if len(style.Content) == 0 {
		removeMappingKey(m, "style")
		changed = true
	}
	return changed
}

// format5ManifestFile reads and converts one manifest file.
func format5ManifestFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out, err := convertFormat5Manifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

// convertFormat5Manifest sets the manifest format to 5 and keeps its comments
// and ${VAR} references.
func convertFormat5Manifest(data []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("the configuration is not a YAML mapping")
	}
	setFormat(doc.Content[0], FormatVersion)
	return marshalDocument(&doc)
}

// convertFormat5Stage converts a staged config tree to format 5 and validates
// it with the loader. The dry run and the real run share this step, so a dry
// run reports what the real run would reject.
func convertFormat5Stage(stage string) (*format5Conversion, error) {
	stageLayout := layoutOf(stage)
	conv, err := convertFormat5Config(stageLayout.Config)
	if err != nil {
		return nil, err
	}
	if err := writeFormat5Conversion(stageLayout.Config, conv); err != nil {
		return nil, err
	}
	manifest, err := format5ManifestFile(stageLayout.ManifestPath())
	if err != nil {
		return nil, err
	}
	if err := writeStagedFile(stageLayout.ManifestPath(), manifest); err != nil {
		return nil, err
	}
	if _, err := loadConfigInstance(stage, false); err != nil {
		return nil, fmt.Errorf("the staged configuration is not valid: %w", err)
	}
	return conv, nil
}

// writeFormat5Conversion writes the converted files to a staged config tree.
func writeFormat5Conversion(configDir string, conv *format5Conversion) error {
	keys := make([]string, 0, len(conv.Files))
	for key := range conv.Files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		path := filepath.Join(configDir, filepath.FromSlash(key))
		if err := atomicfile.WriteFileIn(path, conv.Files[key], 0o755, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// notes names what the conversion did, so the CLI can explain it.
func (c *format5Conversion) notes() []string {
	notes := format5Notes(len(c.Displays), len(c.Pages))
	return append(notes, c.Clamps...)
}

// format5Notes names what the conversion did, so the CLI can explain it.
func format5Notes(displays, pages int) []string {
	var notes []string
	if displays > 0 {
		notes = append(notes, fmt.Sprintf("text scale converted in %d image display type(s): text_scale = (old or 1) × ppi / 72, accepted range %g to %g", displays, minTextScale, maxTextScale))
	}
	if pages > 0 {
		notes = append(notes, fmt.Sprintf("point fields removed from %d page file(s): style.text_size, style.padding and style.rule; a positive numeric divider became divider: true; a zero or null divider was removed; cell style blocks were removed", pages))
	}
	return notes
}

// setMappingValue replaces a mapping value in place or inserts it after the
// given key. A replaced value keeps the comments of the old one.
func setMappingValue(m *yaml.Node, key, after string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value != key {
			continue
		}
		old := m.Content[i+1]
		value.HeadComment = old.HeadComment
		value.LineComment = old.LineComment
		value.FootComment = old.FootComment
		m.Content[i+1] = value
		return
	}
	at := len(m.Content)
	if after != "" {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == after {
				at = i + 2
				break
			}
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	out := make([]*yaml.Node, 0, len(m.Content)+2)
	out = append(out, m.Content[:at]...)
	out = append(out, keyNode, value)
	out = append(out, m.Content[at:]...)
	m.Content = out
}

// format5FloatNode writes a converted factor without trailing zeros. An
// integral value keeps the int tag, so it reads back as a float either way.
func format5FloatNode(v float64) *yaml.Node {
	if v == math.Trunc(v) {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(v), 10)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(v, 'f', -1, 64)}
}
