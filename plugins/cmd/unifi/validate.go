package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateUnifiConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateUnifiConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	raw := strings.TrimRight(strings.TrimSpace(cfg.String("url", "")), "/")
	if base, err := url.Parse(raw); err != nil || base.Scheme != "https" || base.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "url", Message: "expected an https address such as https://192.168.1.1"})
	}
	if strings.TrimSpace(cfg.String("api_key", "")) == "" {
		errs = append(errs, plugin.ConfigError{Key: "api_key", Message: "is empty"})
	}
	refresh, err := cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: fmt.Sprintf("must be at least %s", minRefresh)})
	}
	return errs
}

// ValidateConfig checks the UniFi plugin config without network or state
// (ADR 0267).
func (u *unifi) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateUnifiConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
