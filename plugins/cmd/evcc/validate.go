package main

import (
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateEvccConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateEvccConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	u, err := url.Parse(strings.TrimRight(cfg.String("url", ""), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "url", Message: "expected http(s)://host:port"})
	}
	refresh, refreshErr := cfg.Duration("refresh", 30*time.Second)
	if refreshErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: refreshErr.Error()})
	} else if refresh < 10*time.Second {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least 10s"})
	}
	historyRefresh, err := cfg.Duration("history_refresh", 15*time.Minute)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "history_refresh", Message: err.Error()})
	} else if historyRefresh < time.Minute {
		errs = append(errs, plugin.ConfigError{Key: "history_refresh", Message: "must be at least 1m"})
	}
	staleDefault := 3 * refresh
	if refreshErr != nil {
		staleDefault = 90 * time.Second
	}
	staleAfter, err := cfg.Duration("stale_after", staleDefault)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
	} else if refreshErr == nil && staleAfter < refresh {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
	}
	return errs
}

// ValidateConfig checks the evcc plugin config without network or state
// (ADR 0267).
func (e *evcc) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateEvccConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
