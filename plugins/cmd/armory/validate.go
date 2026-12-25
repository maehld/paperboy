package main

import (
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateArmoryConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateArmoryConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	if d, err := cfg.Duration("refresh", 30*time.Minute); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if d < time.Minute {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least 1m"})
	}
	for _, s := range cfg.Strings("characters") {
		if _, err := parseName(s); err != nil {
			errs = append(errs, plugin.ConfigError{Key: "characters", Message: err.Error()})
		}
	}
	return errs
}

// ValidateConfig checks the armory plugin config without network or state
// (ADR 0267).
func (a *armory) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateArmoryConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
