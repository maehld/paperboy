package main

import (
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateDeparturesConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateDeparturesConfig(cfg plugin.Values) plugin.ConfigErrors {
	for _, key := range []string{"stop", "targets", "directions"} {
		if _, ok := cfg[key]; !ok {
			continue
		}
		switch key {
		case "stop":
			return plugin.ConfigErrors{{Key: key, Message: `is no longer a config key, list it under stops: stops: [{name: "<name>", stop: "<stop>"}]`}}
		case "targets":
			return plugin.ConfigErrors{{Key: key, Message: `is no longer a config key, list those stops under stops: stops: [{name: "<name>", stop: "<stop>"}]`}}
		default:
			return plugin.ConfigErrors{{Key: key, Message: "is no longer a config key, select a direction on the widget instead"}}
		}
	}
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	u, err := url.Parse(strings.TrimRight(cfg.String("base", defaultBase), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected http(s)://host/path of the EFA installation"})
	}
	refresh, refreshErr := cfg.Duration("refresh", 60*time.Second)
	if refreshErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: refreshErr.Error()})
	} else if refresh < 30*time.Second {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least 30s"})
	}
	staleDefault := 3 * refresh
	if refreshErr != nil {
		staleDefault = 3 * time.Minute
	}
	staleAfter, err := cfg.Duration("stale_after", staleDefault)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
	} else if refreshErr == nil && staleAfter < refresh {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
	}
	if max := cfg.Int("max", 8); max < 1 || max > 20 {
		errs = append(errs, plugin.ConfigError{Key: "max", Message: "must be between 1 and 20"})
	}
	if walk := cfg.Int("walk_minutes", 0); walk < 0 || walk > 120 {
		errs = append(errs, plugin.ConfigError{Key: "walk_minutes", Message: "must be between 0 and 120"})
	}
	if _, err := parseStops(cfg["stops"]); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "stops", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the departures plugin config without network or state
// (ADR 0267).
func (p *departures) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateDeparturesConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
