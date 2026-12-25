package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateGithubConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateGithubConfig(cfg plugin.Values) plugin.ConfigErrors {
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
	api := strings.TrimRight(strings.TrimSpace(cfg.String("api", defaultAPI)), "/")
	if u, err := url.Parse(api); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "api", Message: "is not an http(s) URL"})
	}
	if _, err := parseRepositories(cfg["repositories"]); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "repositories", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the github plugin config without network or state
// (ADR 0267).
func (p *github) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateGithubConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
