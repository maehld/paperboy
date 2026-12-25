package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
	"github.com/maehld/paperboy/sdk/render"
)

// fixture serves one repository. Every endpoint answers 304 when the request
// carries its ETag.
type fixture struct {
	mu       sync.Mutex
	requests int
	auth     []string
}

func newFixture(t *testing.T, now time.Time) (*httptest.Server, *fixture) {
	t.Helper()
	f := &fixture{}
	// The answers are the raw JSON of the GitHub REST API, so the fixtures do
	// not share field tags with the decoding structs.
	at := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339) }
	handlers := map[string]string{
		"/repos/acme/widget": `{
			"full_name": "acme/widget",
			"default_branch": "main",
			"open_issues_count": 3
		}`,
		"/repos/acme/widget/issues": fmt.Sprintf(`[
			{
				"number": 1,
				"title": "Fix the header",
				"user": {"login": "alice"},
				"labels": [{"name": "bug"}],
				"created_at": %q,
				"updated_at": %q
			},
			{
				"number": 7,
				"title": "A pull request in the issue list",
				"user": {"login": "bob"},
				"pull_request": {"url": "https://api.github.com/repos/acme/widget/pulls/7"},
				"created_at": %q,
				"updated_at": %q
			}
		]`, at(-48*time.Hour), at(-2*time.Hour), at(-48*time.Hour), at(-2*time.Hour)),
		"/repos/acme/widget/pulls": fmt.Sprintf(`[
			{
				"number": 9,
				"title": "Add the plugin",
				"user": {"login": "carol"},
				"draft": true,
				"created_at": %q,
				"updated_at": %q
			}
		]`, at(-24*time.Hour), at(-time.Hour)),
		"/repos/acme/widget/actions/runs": fmt.Sprintf(`{
			"total_count": 4,
			"workflow_runs": [
				{"id": 4, "workflow_id": 1, "name": "CI", "head_branch": "main", "event": "push", "status": "completed", "conclusion": "failure", "created_at": %q},
				{"id": 3, "workflow_id": 2, "name": "Docs", "head_branch": "feature", "event": "push", "status": "completed", "conclusion": "failure", "created_at": %q},
				{"id": 2, "workflow_id": 1, "name": "CI", "head_branch": "main", "event": "push", "status": "completed", "conclusion": "success", "created_at": %q},
				{"id": 1, "workflow_id": 2, "name": "Docs", "head_branch": "main", "event": "schedule", "status": "completed", "conclusion": "success", "created_at": %q}
			]
		}`, at(0), at(-10*time.Minute), at(-time.Hour), at(-2*time.Hour)),
		"/repos/acme/widget/commits": fmt.Sprintf(`[
			{
				"sha": "abcdef1234567890",
				"commit": {
					"message": "Add the plugin\n\nA longer body.",
					"author": {"name": "Carol", "date": %q}
				},
				"author": {"login": "carol"}
			}
		]`, at(-5*time.Minute)),
	}
	mux := http.NewServeMux()
	for path, body := range handlers {
		path, body := path, body
		etag := `"` + path + `"`
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.requests++
			f.auth = append(f.auth, r.Header.Get("Authorization"))
			f.mu.Unlock()
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
			_, _ = w.Write([]byte(body))
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, f
}

func configured(t *testing.T, api string, now time.Time) *github {
	t.Helper()
	p := newPlugin()
	cfg := plugin.Values{
		"repositories": []any{"acme/widget"},
		"token":        "secret",
		"refresh":      "5m",
		"api":          api,
	}
	if err := p.Configure(cfg, &plugin.Request{Version: plugin.Version}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	changed, failed := p.reload(context.Background())
	_ = changed
	if failed {
		t.Fatalf("reload failed: %v", p.data[0].err)
	}
	return p
}

func TestFetch(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)

	d := p.data[0]
	if d.openIssues != 2 {
		t.Errorf("open issues = %d, want 2", d.openIssues)
	}
	if d.openPulls != 1 {
		t.Errorf("open pulls = %d, want 1", d.openPulls)
	}
	if d.failing != 1 {
		t.Errorf("failing workflows = %d, want 1", d.failing)
	}
	if len(d.commits) != 1 || d.commits[0].Message != "Add the plugin" {
		t.Errorf("commits = %+v", d.commits)
	}
	if d.commits[0].Author != "carol" {
		t.Errorf("commit author = %q, want carol", d.commits[0].Author)
	}
}

func TestPrepareAndRender(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)
	req := &plugin.Request{Version: plugin.Version, Now: now, Language: "de"}
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, name := range []string{"repo", "issues", "pulls", "runs", "commits"} {
		w := plugin.WidgetRequest{
			Widget: name,
			Layout: plugin.Layout{Cell: plugin.CellSize{Width: 400, Height: 160}, PaddingPx: 4, RulePx: 1, BodyPx: 16},
			Args:   map[string]any{"limit": 2},
		}
		img := render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)
		if err := p.Render(req, w, img); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !hasInk(img) {
			t.Errorf("%s: empty image", name)
		}
	}
}

func TestRenderTooSmall(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)
	req := &plugin.Request{Version: plugin.Version, Now: now}
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	w := plugin.WidgetRequest{Widget: "repo",
		Layout: plugin.Layout{Cell: plugin.CellSize{Width: 40, Height: 20}, BodyPx: 16}}
	if err := p.Render(req, w, render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)); !errors.Is(err, plugin.ErrTooSmall) {
		t.Errorf("err = %v, want ErrTooSmall", err)
	}
	w.Widget = "unknown"
	if err := p.Render(req, w, render.NewCanvas(w.Layout.Cell.Width, w.Layout.Cell.Height, 4)); !errors.Is(err, plugin.ErrUnknownWidget) {
		t.Errorf("err = %v, want ErrUnknownWidget", err)
	}
}

// TestListStatusSitsAtTheRight keeps the status column at the right edge and
// the title in its own column.
func TestListStatusSitsAtTheRight(t *testing.T) {
	req := &plugin.Request{Now: time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC), Language: "de", Timezone: "Europe/Berlin"}
	w := plugin.WidgetRequest{Widget: "issues", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 4, RulePx: 1, BodyPx: 16}}
	img := render.NewCanvas(400, 200, 4)
	items := []listItem{
		{Title: "Fix the header", Meta: "#1 · alice", Status: "3", Alarm: true},
		{Title: "A second row", Meta: "#2 · bob", Status: "1"},
	}
	if err := renderList(req, w, img, "", "", items); err != nil {
		t.Fatal(err)
	}
	inner := img.Rect.Inset(4)
	if !hasInkIn(img, image.Rect(inner.Max.X-30, inner.Min.Y, inner.Max.X, inner.Max.Y)) {
		t.Error("no status ink at the right edge")
	}
}

// TestListDrawsNoRowDivider pins the shared row without dividers: the header
// keeps its rule, the rows do not draw one.
func TestListDrawsNoRowDivider(t *testing.T) {
	req := &plugin.Request{Now: time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC), Language: "de", Timezone: "Europe/Berlin"}
	w := plugin.WidgetRequest{Widget: "issues", Layout: plugin.Layout{
		Cell: plugin.CellSize{Width: 400, Height: 200}, PaddingPx: 4, RulePx: 1, BodyPx: 16}}
	img := render.NewCanvas(400, 200, 4)
	items := []listItem{
		{Title: "Fix the header", Meta: "#1 · alice · 2 h ago"},
		{Title: "A second row", Meta: "#2 · bob · 3 h ago"},
		{Title: "A third row", Meta: "#3 · carol · 5 h ago"},
	}
	if err := renderList(req, w, img, "acme/widget", "", items); err != nil {
		t.Fatal(err)
	}
	inner := img.Rect.Inset(4)
	if got := listRules(img, inner); got != 1 {
		t.Errorf("%d rules, want only the header rule", got)
	}
}

func TestValues(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)
	req := &plugin.Request{
		Version: plugin.Version, Now: now, Language: "en",
		ValueArgs: plugin.Values{"repo": "widget"},
		Values:    []string{"open-issues", "open-pulls", "failed-runs", "last-commit", "last-commit-at", "last-run", "last-run-at", "state"},
	}
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	values, err := p.Values(req)
	if err != nil {
		t.Fatalf("values: %v", err)
	}
	for name, want := range map[string]float64{"open-issues": 2, "open-pulls": 1, "failed-runs": 1} {
		v, ok := values[name]
		if !ok || v.Number == nil || *v.Number != want {
			t.Errorf("%s = %+v, want %v", name, v, want)
		}
	}
	if v := values["last-commit"]; v.Text == nil || *v.Text != "abcdef1 Add the plugin" {
		t.Errorf("last-commit = %+v", v)
	}
	if v := values["last-run"]; v.Text == nil || *v.Text != "CI – failed" {
		t.Errorf("last-run = %+v", v)
	}
	if v := values["state"]; v.Enum == nil || *v.Enum != "failing" {
		t.Errorf("state = %+v", v)
	}
	if v := values["last-commit-at"]; v.Timestamp == nil {
		t.Errorf("last-commit-at = %+v", v)
	}
}

func TestETagKeepsData(t *testing.T) {
	now := time.Now()
	srv, f := newFixture(t, now)
	p := configured(t, srv.URL, now)
	first := f.requests
	changed, failed := p.reload(context.Background())
	if changed || failed {
		t.Fatalf("second reload: changed=%v failed=%v", changed, failed)
	}
	if f.requests-first != 5 {
		t.Errorf("requests = %d, want 5", f.requests-first)
	}
	if d := p.data[0]; d.openIssues != 2 || d.openPulls != 1 || d.failing != 1 {
		t.Errorf("counts changed after 304: %+v", d)
	}
	for _, auth := range f.auth {
		if auth != "Bearer secret" {
			t.Fatalf("Authorization = %q", auth)
		}
	}
}

// A truncated answer keeps the old ETag, and a response that never decoded
// leaves the ETag empty so the next request asks for the full body.
func TestTruncatedResponseKeepsETag(t *testing.T) {
	var mu sync.Mutex
	var ifNone []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		call := calls
		calls++
		ifNone = append(ifNone, r.Header.Get("If-None-Match"))
		mu.Unlock()
		switch call {
		case 0:
			w.Header().Set("ETag", `"broken"`)
			_, _ = w.Write([]byte(`{"full_name":`))
		case 1:
			w.Header().Set("ETag", `"good"`)
			_ = json.NewEncoder(w).Encode(repoResponse{FullName: "acme/widget", DefaultBranch: "main"})
		case 2:
			w.Header().Set("ETag", `"broken-again"`)
			_, _ = w.Write([]byte(`{"full_name":`))
		default:
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer srv.Close()
	p := newPlugin()
	p.api, p.client = srv.URL, srv.Client()
	var out repoResponse
	etag := ""
	if _, _, err := p.get(context.Background(), "/repos/acme/widget", &etag, &out); err == nil {
		t.Fatal("truncated answer accepted")
	}
	if etag != "" {
		t.Fatalf("truncated answer stored ETag %q", etag)
	}
	if _, _, err := p.get(context.Background(), "/repos/acme/widget", &etag, &out); err != nil {
		t.Fatal(err)
	}
	if etag != `"good"` {
		t.Fatalf("ETag = %q, want \"good\"", etag)
	}
	if _, _, err := p.get(context.Background(), "/repos/acme/widget", &etag, &out); err == nil {
		t.Fatal("truncated answer accepted")
	}
	if etag != `"good"` {
		t.Fatalf("truncated answer replaced ETag with %q", etag)
	}
	if _, _, err := p.get(context.Background(), "/repos/acme/widget", &etag, &out); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "", `"good"`, `"good"`}
	if len(ifNone) != len(want) {
		t.Fatalf("If-None-Match = %q, want %q", ifNone, want)
	}
	for i := range want {
		if ifNone[i] != want[i] {
			t.Errorf("request %d If-None-Match = %q, want %q", i, ifNone[i], want[i])
		}
	}
}

func TestParseRepositories(t *testing.T) {
	repos, err := parseRepositories([]any{"acme/widget", map[string]any{"name": "other", "repo": "acme/other"}})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(repos) != 2 || repos[0].Name != "widget" || repos[1].Name != "other" {
		t.Errorf("repos = %+v", repos)
	}
	for _, raw := range []any{
		[]any{"no-slash"},
		[]any{"acme/widget", "acme/widget"},
		[]any{"acme/widget", map[string]any{"repo": "acme/widget"}},
		[]any{"acme/widget", map[string]any{"repo": "acme/widget", "extra": true}},
	} {
		if _, err := parseRepositories(raw); err == nil {
			t.Errorf("parseRepositories(%v) accepted an invalid list", raw)
		}
	}
}

func TestConfigure(t *testing.T) {
	p := newPlugin()
	valid := plugin.Values{"repositories": []any{"acme/widget"}}
	if err := p.Configure(valid, &plugin.Request{Version: plugin.Version}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	if p.refresh != defaultRefresh || p.api != defaultAPI {
		t.Errorf("defaults: refresh=%v api=%q", p.refresh, p.api)
	}
	for name, cfg := range map[string]plugin.Values{
		"short refresh": {"repositories": []any{"acme/widget"}, "refresh": "1m"},
		"bad api":       {"repositories": []any{"acme/widget"}, "api": "ftp://example.com"},
		"unknown key":   {"repositories": []any{"acme/widget"}, "tokn": "x"},
	} {
		if err := p.Configure(cfg, &plugin.Request{Version: plugin.Version}); err == nil {
			t.Errorf("%s: configure accepted it", name)
		}
	}
}

// TestMinimumCellsFollowTheBody pins the former absolute minimums as shares of
// the body text: 100 × 64 px, a 24 px column and a 60 × 25 px list at a body
// of 16 px, and twice each at a body of 32 px (ADR 0208).
func TestMinimumCellsFollowTheBody(t *testing.T) {
	for _, tc := range []struct {
		name         string
		body         float64
		repoW, repoH int
		columnW      int
		listW, listH int
	}{
		{"100 %", 16, 100, 64, 24, 60, 25},
		{"200 %", 32, 200, 128, 48, 120, 49},
	} {
		if !repoFits(image.Rect(0, 0, tc.repoW, tc.repoH), tc.body) {
			t.Errorf("%s: the overview does not fit %d × %d", tc.name, tc.repoW, tc.repoH)
		}
		if repoFits(image.Rect(0, 0, tc.repoW-1, tc.repoH), tc.body) {
			t.Errorf("%s: the overview accepted %d px width", tc.name, tc.repoW-1)
		}
		if repoFits(image.Rect(0, 0, tc.repoW, tc.repoH-1), tc.body) {
			t.Errorf("%s: the overview accepted %d px height", tc.name, tc.repoH-1)
		}
		if !columnFits(tc.columnW, tc.body) {
			t.Errorf("%s: a %d px column does not fit", tc.name, tc.columnW)
		}
		if columnFits(tc.columnW-1, tc.body) {
			t.Errorf("%s: a %d px column fits", tc.name, tc.columnW-1)
		}
		if !listFits(image.Rect(0, 0, tc.listW, tc.listH), tc.body, 1) {
			t.Errorf("%s: the list does not fit %d × %d", tc.name, tc.listW, tc.listH)
		}
		if listFits(image.Rect(0, 0, tc.listW-1, tc.listH), tc.body, 1) {
			t.Errorf("%s: the list accepted %d px width", tc.name, tc.listW-1)
		}
		if listFits(image.Rect(0, 0, tc.listW, tc.listH-1), tc.body, 1) {
			t.Errorf("%s: the list accepted %d px height", tc.name, tc.listH-1)
		}
	}
}

// TestLayoutBoundaryRenders renders the minimum cells through the widget
// path. At 200 % the relative gate must reject a 150 px wide overview and a
// 90 px wide list, while the old absolute 100 and 60 px gates drew them. The
// 100 % counterparts reject under either gate.
func TestLayoutBoundaryRenders(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)
	req := &plugin.Request{Version: plugin.Version, Now: now, Language: "en"}
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, tc := range []struct {
		name          string
		widget        string
		body          float64
		padding       int
		width, height int // the cell, not the inner rectangle
		tooSmall      bool
	}{
		// 6.25 × body is 200 px at 200 % and 100 px at 100 %. The cell leaves
		// 150 × 128 px inside the padding at 200 % and 76 × 65 px at 100 %.
		{"repo 200 %, below the gate", "repo", 32, 9, 168, 146, true},
		{"repo 100 %, below the gate", "repo", 16, 4, 84, 73, true},
		{"repo 200 %, at the gate", "repo", 32, 9, 218, 146, false},
		{"repo 100 %, at the gate", "repo", 16, 4, 108, 72, false},
		// 3.75 × body is 120 px at 200 % and 60 px at 100 %. The cell leaves
		// 90 × 48 px inside the padding at 200 % and 45 × 24 px at 100 %; the
		// gate needs one 49 px or 25 px list row.
		{"issues 200 %, below the gate", "issues", 32, 9, 108, 66, true},
		{"issues 100 %, below the gate", "issues", 16, 4, 53, 32, true},
		{"issues 200 %, at the gate", "issues", 32, 9, 138, 67, false},
		{"issues 100 %, at the gate", "issues", 16, 4, 68, 33, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := plugin.WidgetRequest{
				Widget: tc.widget,
				Layout: plugin.Layout{
					Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
					BodyPx:    tc.body,
					PaddingPx: tc.padding,
					RulePx:    1,
				},
			}
			img := render.NewCanvas(tc.width, tc.height, 4)
			err := p.Render(req, w, img)
			if tc.tooSmall {
				if !errors.Is(err, plugin.ErrTooSmall) {
					t.Fatalf("error = %v, want ErrTooSmall", err)
				}
				if hasInk(img) {
					t.Error("the rejected cell drew ink")
				}
				return
			}
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			if !hasInk(img) {
				t.Error("the boundary cell is empty")
			}
		})
	}
}

// TestLayoutParity draws the overview and a list in a 800 × 480 cell at 100 %
// and in the same logical cell at 200 % on 1600 × 960. Both scales take the
// same branch and show the same content (ADR 0208).
func TestLayoutParity(t *testing.T) {
	now := time.Now()
	srv, _ := newFixture(t, now)
	p := configured(t, srv.URL, now)
	req := &plugin.Request{Version: plugin.Version, Now: now, Language: "en"}
	if err := p.Prepare(req); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for _, tc := range []struct {
		name          string
		width, height int
		body          float64
		padding, rule int
	}{
		{"100 %", 800, 480, 16, 4, 1},
		{"200 %", 1600, 960, 32, 9, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			layout := plugin.Layout{
				Cell:      plugin.CellSize{Width: tc.width, Height: tc.height},
				BodyPx:    tc.body,
				PaddingPx: tc.padding,
				RulePx:    tc.rule,
			}
			inner := image.Rect(0, 0, tc.width, tc.height).Inset(tc.padding)
			base := max(tc.body, render.MinSize)

			if !repoFits(inner, base) || !columnFits(inner.Dx()/3, base) {
				t.Fatalf("the overview branch closed in %v", inner)
			}
			repo := render.NewCanvas(tc.width, tc.height, 4)
			if err := p.Render(req, plugin.WidgetRequest{Widget: "repo", Layout: layout}, repo); err != nil {
				t.Fatalf("repo: %v", err)
			}
			if !hasInkIn(repo, image.Rect(0, 0, tc.width/2, tc.height/4)) {
				t.Error("repo: the title is missing")
			}
			for i := 0; i < 3; i++ {
				r := image.Rect(i*tc.width/3, 0, (i+1)*tc.width/3, tc.height/2)
				if !hasInkIn(repo, r) {
					t.Errorf("repo: count column %d is missing", i)
				}
			}
			if !hasInkIn(repo, image.Rect(0, tc.height*3/4, tc.width, tc.height)) {
				t.Error("repo: the commit footer is missing")
			}

			if !listFits(inner, base, tc.rule) {
				t.Fatalf("the list branch closed in %v", inner)
			}
			list := render.NewCanvas(tc.width, tc.height, 4)
			if err := p.Render(req, plugin.WidgetRequest{Widget: "issues", Layout: layout}, list); err != nil {
				t.Fatalf("issues: %v", err)
			}
			// The fixture has two open issues; both rows share the cell.
			for i := 0; i < 2; i++ {
				r := image.Rect(0, i*tc.height/2, tc.width, (i+1)*tc.height/2)
				if !hasInkIn(list, r) {
					t.Errorf("issues: row %d is missing", i)
				}
			}
		})
	}
}

func TestFailedWorkflows(t *testing.T) {
	runs := []run{
		{WorkflowID: 6, Branch: "main", Status: "in_progress"},
		{WorkflowID: 1, Branch: "main", Status: "completed", Conclusion: "failure"},
		{WorkflowID: 1, Branch: "main", Status: "completed", Conclusion: "failure"},
		{WorkflowID: 2, Branch: "main", Status: "completed", Conclusion: "cancelled"},
		{WorkflowID: 3, Branch: "feature", Status: "completed", Conclusion: "failure"},
		{WorkflowID: 4, Branch: "main", Status: "in_progress"},
		{WorkflowID: 6, Branch: "main", Status: "completed", Conclusion: "failure"},
	}
	if n := failedWorkflows(runs, "main"); n != 2 {
		t.Errorf("failedWorkflows = %d, want 2", n)
	}
}

func TestAPIRateLimitError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "1700000000")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	defer srv.Close()
	p := newPlugin()
	cfg := plugin.Values{"repositories": []any{"acme/widget"}, "api": srv.URL}
	if err := p.Configure(cfg, &plugin.Request{Version: plugin.Version}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	p.reload(context.Background())
	if err := p.data[0].err; err == nil || !strings.Contains(err.Error(), "rate limit exhausted") {
		t.Errorf("err = %v", err)
	}
}

func hasInk(img *image.Paletted) bool {
	return hasInkIn(img, img.Rect)
}

// hasInkIn reports whether r holds a pixel that is not the white index.
func hasInkIn(img *image.Paletted, r image.Rectangle) bool {
	white := uint8(len(img.Palette) - 1)
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				return true
			}
		}
	}
	return false
}

// TestListUsesTheDisplayRowRole keeps a long title at the display type's row
// size and shortens it instead of shrinking the text (ADR 0218).
func TestListUsesTheDisplayRowRole(t *testing.T) {
	req := &plugin.Request{Version: plugin.Version, Language: "en"}
	inner := image.Rect(0, 0, 300, 100).Inset(4)
	draw := func(role float64) *image.Paletted {
		img := render.NewCanvas(300, 100, 4)
		w := plugin.WidgetRequest{Widget: "issues", Layout: plugin.Layout{
			Cell:      plugin.CellSize{Width: 300, Height: 100},
			PaddingPx: 4, RulePx: 1, BodyPx: 48, RowPx: role}}
		items := []listItem{{Title: strings.Repeat("Long title ", 8), Meta: "author"}}
		if err := renderList(req, w, img, "", "", items); err != nil {
			t.Fatal(err)
		}
		return img
	}
	small, large := inkBands(draw(33.6), inner), inkBands(draw(48), inner)
	if len(small) == 0 || len(large) == 0 {
		t.Fatalf("bands: small %v, large %v", small, large)
	}
	if small[0][1] >= large[0][1] {
		t.Errorf("title ink %d px at 33.6 and %d px at 48, want the larger role", small[0][1], large[0][1])
	}
}

// inkBands returns the first row and height of every band of ink rows in r.
func inkBands(img *image.Paletted, r image.Rectangle) [][2]int {
	white := uint8(len(img.Palette) - 1)
	var bands [][2]int
	start := -1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		dark := false
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				dark = true
				break
			}
		}
		if dark && start < 0 {
			start = y
		}
		if !dark && start >= 0 {
			bands = append(bands, [2]int{start, y - start})
			start = -1
		}
	}
	if start >= 0 {
		bands = append(bands, [2]int{start, r.Max.Y - start})
	}
	return bands
}

// TestEmptyListUsesTheDisplayRowRole draws the empty message at the display
// role, so a dense display fits it in a cell that holds one row (ADR 0218).
func TestEmptyListUsesTheDisplayRowRole(t *testing.T) {
	req := &plugin.Request{Version: plugin.Version, Language: "en"}
	img := render.NewCanvas(300, 48, 4)
	w := plugin.WidgetRequest{Widget: "issues", Layout: plugin.Layout{
		Cell:      plugin.CellSize{Width: 300, Height: 48},
		PaddingPx: 4, RulePx: 1, BodyPx: 48, RowPx: 26.4}}
	if err := renderList(req, w, img, "", "No issues", nil); err != nil {
		t.Fatalf("empty list: %v", err)
	}
	if !hasInk(img) {
		t.Error("the empty message is missing")
	}
}

// listRules counts the horizontal rules that span the inner width.
func listRules(img *image.Paletted, inner image.Rectangle) int {
	white := uint8(len(img.Palette) - 1)
	rules, band := 0, false
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		dark := 0
		for x := inner.Min.X; x < inner.Max.X; x++ {
			if img.ColorIndexAt(x, y) != white {
				dark++
			}
		}
		full := dark >= inner.Dx()-1
		if full && !band {
			rules++
		}
		band = full
	}
	return rules
}
