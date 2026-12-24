package page

import "github.com/maehld/paperboy/sdk/plugin"

// PageInfo returns the page information a widget of this page receives.
func (t *Template) PageInfo(d Display, c Context) plugin.PageInfo { return t.pageInfo(d, c) }

// WarmWidgets builds the cell batch of one image page without status-bar
// chrome. Warming requests only the cached plugin cells, not built-in chrome
// that Paperboy never caches.
func (t *Template) WarmWidgets(d Display, c Context) Batch {
	b := Batch{Levels: d.levels(), Charset: d.Charset, Page: t.pageInfo(d, c), WarmKey: c.WarmKey}
	for _, p := range t.placedCells(d) {
		b.Widgets = append(b.Widgets, WidgetRequest{Plugin: p.cell.Plugin(), Widget: p.cell.Name(), Args: p.cell.Args,
			Layout: t.pluginLayout(p.cell, d, p.rect.Dx(), p.rect.Dy())})
	}
	return b
}

// ValueBatch builds the value requests of one text page. It returns the
// deduplicated request list and the index of each cell key.
func (t *Template) valueRequests() ([]ValueRequest, map[valueKey]int) {
	var requests []ValueRequest
	index := map[valueKey]int{}
	for _, cell := range t.Cells {
		if cell.Value == "" {
			continue
		}
		k := keyOf(cell)
		if _, ok := index[k]; !ok {
			index[k] = len(requests)
			requests = append(requests, ValueRequest{Plugin: cell.ValuePlugin(), Name: cell.ValueKey(), Args: cell.Args})
		}
	}
	return requests, index
}

// ValuesBatch builds the value batch of one text page for warming.
func (t *Template) ValuesBatch(d Display, c Context) ValueBatch {
	requests, _ := t.valueRequests()
	return ValueBatch{Page: t.pageInfo(d, c), Device: c.Device, WarmKey: c.WarmKey,
		Values: requests, ServerStatus: c.ServerStatus}
}
