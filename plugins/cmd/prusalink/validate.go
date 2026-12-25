package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validatePrusaLinkConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validatePrusaLinkConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	raw := strings.TrimRight(strings.TrimSpace(cfg.String("url", "")), "/")
	if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "url", Message: "is not an http(s) URL"})
	}
	refresh, err := cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: fmt.Sprintf("must be at least %s", minRefresh)})
	}
	return errs
}

// ValidateConfig checks the PrusaLink plugin config without network or state
// (ADR 0267).
func (p *prusalink) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validatePrusaLinkConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
