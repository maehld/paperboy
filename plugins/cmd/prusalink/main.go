// Command prusalink is a Paperboy plugin (ADR 0049) that shows the state of a
// Prusa 3D printer. It reads the local PrusaLink API of the printer and keeps
// the last answer, so a page never waits for the machine. A printer that is
// switched off shows as offline instead of an error.
//
//	plugins:
//	  prusalink:
//	    config:
//	      url: http://prusa-core-one.local
//	      api_key: ${PRUSALINK_API_KEY}
//
//	pages/drucker.yaml:
//	  cells:
//	    - { at: [0, 0], span: [4, 4], widget: prusalink/progress }
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

const (
	defaultRefresh = time.Minute
	minRefresh     = 30 * time.Second
	requestTimeout = 15 * time.Second
	initialWait    = 2 * time.Second
	retryOnErrors  = 30 * time.Second
	// digestUser is the only user the PrusaLink API knows (ADR 0149).
	digestUser = "maker"
	userAgent  = "paperboy-prusalink (+https://github.com/maehld/paperboy)"
)

// valueKeys are the states the printer reports, as the keys of the state
// value (ADR 0127), and offline for a printer that does not answer. A plan
// condition names one of them.
var valueKeys = []string{
	"idle", "busy", "printing", "paused", "finished",
	"stopped", "error", "attention", "ready", "offline",
}

func main() {
	plugin.Serve(newPlugin())
}

func newPlugin() *prusalink {
	return &prusalink{
		client:    &http.Client{Timeout: requestTimeout},
		auth:      &digestAuth{},
		firstWait: initialWait,
	}
}

// prusalink is the plugin.
type prusalink struct {
	plugin.Demand

	client    *http.Client
	base      string
	apiKey    string
	refresh   time.Duration
	auth      *digestAuth
	firstWait time.Duration

	mu        sync.Mutex
	cur       snapshot
	ready     chan struct{}
	snap      snapshot
	firstLate bool // Prepare served the offline snapshot before the first answer
}

var configKeys = map[string]plugin.Arg{
	"url": {
		Order: 1,
		Type:  "string", Required: true,
		Description: "PrusaLink address of the printer, e.g. http://prusa-core-one.local",
	},
	"api_key": {
		Order: 2,
		Type:  "string", Required: true, Secret: true,
		Description: "PrusaLink API key from the printer's network settings",
	},
	"refresh": {
		Order: 3,
		Type:  "duration", Default: "1m",
		Description: "how often the printer is read, at least 30s",
	},
}

func (p *prusalink) Describe() plugin.Description {
	image := []string{plugin.KindImage}
	return plugin.Description{
		Title:   "PrusaLink printer",
		Version: version(),
		Config:  configKeys,
		Values: []plugin.ValueSpec{
			{Name: "state", Title: "Printer state", Type: plugin.ValueEnum, Enum: valueKeys},
			{Name: "progress", Title: "Print progress", Type: plugin.ValueNumber, Unit: "%", Precision: 0},
			{Name: "time-remaining", Title: "Time remaining", Type: plugin.ValueDuration},
			{Name: "time-printing", Title: "Time printing", Type: plugin.ValueDuration},
			{Name: "nozzle", Title: "Nozzle temperature", Type: plugin.ValueNumber, Unit: "°C", Precision: 0},
			{Name: "bed", Title: "Bed temperature", Type: plugin.ValueNumber, Unit: "°C", Precision: 0},
			{Name: "job", Title: "Print job", Type: plugin.ValueText},
		},
		Widgets: []plugin.WidgetInfo{
			{
				Widget: "printer", Title: "State, progress and temperatures", Kinds: image,
				MinWidth: 160, MinHeight: 70,
			},
			{
				Widget: "progress", Title: "Progress as a ring", Kinds: image,
				MinWidth: 130, MinHeight: 90,
			},
			{
				Widget: "temperatures", Title: "Nozzle and bed temperature", Kinds: image,
				MinWidth: 150, MinHeight: 70,
			},
		},
	}
}

func (p *prusalink) Configure(cfg plugin.Values, req *plugin.Request) error {
	if req.Version != 0 && req.Version < 9 {
		return fmt.Errorf("prusalink needs Paperboy protocol 9 or newer; this Paperboy reports %d", req.Version)
	}
	if errs := validatePrusaLinkConfig(cfg); len(errs) > 0 {
		return errs
	}
	raw := strings.TrimRight(strings.TrimSpace(cfg.String("url", "")), "/")
	refresh, _ := cfg.Duration("refresh", defaultRefresh)
	p.base = raw
	p.apiKey = strings.TrimSpace(cfg.String("api_key", ""))
	p.refresh = refresh
	return nil
}

// Start reads the printer now and then after refresh (sooner after errors),
// and reports a change when what the widgets show moves.
func (p *prusalink) Start(ctx context.Context, notify func(widgets ...string)) {
	p.mu.Lock()
	p.ready = make(chan struct{})
	ready := p.ready
	p.mu.Unlock()
	go func() {
		first := true
		var next time.Time
		for {
			if !next.IsZero() {
				if !p.Wait(ctx, 0) {
					return
				}
				if wait := time.Until(next); wait > 0 {
					select {
					case <-ctx.Done():
						return
					case <-time.After(wait):
					}
					continue
				}
			}
			changed, failed := p.reload(ctx)
			if changed {
				// A page that got the offline notice before the first answer
				// has to redraw now.
				p.mu.Lock()
				late := p.firstLate
				p.mu.Unlock()
				if !first || late {
					notify()
				}
			}
			if first {
				close(ready)
				first = false
			}
			wait := p.refresh
			if failed {
				wait = min(wait, retryOnErrors)
			}
			next = time.Now().Add(wait)
		}
	}()
}

// reload reads the status and, while a job exists, its file name. A failed
// request keeps the data it had, so the page never goes blank.
func (p *prusalink) reload(ctx context.Context) (changed, failed bool) {
	p.mu.Lock()
	old := p.cur.signature()
	prev := p.cur
	p.mu.Unlock()

	next := prev
	var st statusResponse
	if err := p.get(ctx, "/api/v1/status", &st); err != nil {
		next.failures = prev.failures + 1
		next.err = err
		fmt.Fprintf(os.Stderr, "prusalink: %v\n", err)
		p.mu.Lock()
		p.cur = next
		changed = old != next.signature()
		p.mu.Unlock()
		return changed, true
	}
	next.status = st
	next.loaded = true
	next.failures = 0
	next.err = nil

	// The status carries the progress, the job answer the file name. The job
	// endpoint answers 204 when the printer knows no job.
	next.job = jobResponse{}
	if st.Job != nil {
		var job jobResponse
		err := p.get(ctx, "/api/v1/job", &job)
		switch {
		case err == nil:
			next.job = job
		case errors.Is(err, errNoJob):
		default:
			next.err = err
			failed = true
			next.job = prev.job
			fmt.Fprintf(os.Stderr, "prusalink: %v\n", err)
		}
	}
	if next.info.Name == "" {
		var info infoResponse
		if err := p.get(ctx, "/api/v1/info", &info); err != nil {
			fmt.Fprintf(os.Stderr, "prusalink: %v\n", err)
		} else {
			next.info = info
		}
	}

	p.mu.Lock()
	p.cur = next
	changed = old != next.signature()
	p.mu.Unlock()
	return changed, failed
}

// Prepare waits a short moment for the first answer and takes the snapshot
// the widgets draw. A printer that does not answer is no error: the widgets
// show it as offline at once, and the background fetch redraws them when it
// answers.
func (p *prusalink) Prepare(*plugin.Request) error {
	p.mu.Lock()
	ready := p.ready
	wait := p.firstWait
	p.mu.Unlock()
	if wait <= 0 {
		wait = initialWait
	}
	late := false
	if ready != nil {
		timer := time.NewTimer(wait)
		select {
		case <-ready:
			timer.Stop()
		case <-timer.C:
			late = true
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if late {
		p.firstLate = true
	}
	p.snap = p.cur
	return nil
}

func (p *prusalink) MaxAge(*plugin.Request) time.Duration { return p.refresh }
