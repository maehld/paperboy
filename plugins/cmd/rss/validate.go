package main

import (
	"fmt"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateRssConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateRssConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	refresh, err := cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: fmt.Sprintf("must be at least %s", minRefresh)})
	}
	if _, err := parseFeeds(cfg["feeds"]); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "feeds", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the RSS plugin config without network or state
// (ADR 0267).
func (p *rss) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateRssConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
