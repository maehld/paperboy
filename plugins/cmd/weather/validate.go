package main

import (
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateWeatherConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateWeatherConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	lat, lon := cfg.Float("lat", 0), cfg.Float("lon", 0)
	if lat < -90 || lat > 90 {
		errs = append(errs, plugin.ConfigError{Key: "lat", Message: "must be within -90..90"})
	}
	if lon < -180 || lon > 180 {
		errs = append(errs, plugin.ConfigError{Key: "lon", Message: "must be within -180..180"})
	}
	refresh, err := cfg.Duration("refresh", 15*time.Minute)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < time.Minute {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least 1m"})
	}
	if err == nil {
		staleAfter, err := cfg.Duration("stale_after", 3*refresh)
		if err != nil {
			errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
		} else if staleAfter < refresh {
			errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
		}
	} else if _, err := cfg.Duration("stale_after", 0); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the weather plugin config without network or state
// (ADR 0267).
func (w *weather) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateWeatherConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
