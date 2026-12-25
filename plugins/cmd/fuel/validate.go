package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateFuelConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateFuelConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	if strings.TrimSpace(cfg.String("apikey", "")) == "" {
		errs = append(errs, plugin.ConfigError{Key: "apikey", Message: "is empty; create a key at https://creativecommons.tankerkoenig.de"})
	}
	number := func(name string) (float64, error) {
		switch v := cfg[name].(type) {
		case float64:
			return v, nil
		case int:
			return float64(v), nil
		}
		return 0, fmt.Errorf("must be a number")
	}
	lat, latErr := number("lat")
	if latErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "lat", Message: latErr.Error()})
	} else if lat < -90 || lat > 90 {
		errs = append(errs, plugin.ConfigError{Key: "lat", Message: "must be within -90..90"})
	}
	lon, lonErr := number("lon")
	if lonErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "lon", Message: lonErr.Error()})
	} else if lon < -180 || lon > 180 {
		errs = append(errs, plugin.ConfigError{Key: "lon", Message: "must be within -180..180"})
	}
	radius := 5.0
	if _, ok := cfg["radius"]; ok {
		v, err := number("radius")
		if err != nil {
			errs = append(errs, plugin.ConfigError{Key: "radius", Message: err.Error()})
		} else {
			radius = v
		}
	}
	if radius <= 0 || radius > maxRadius {
		errs = append(errs, plugin.ConfigError{Key: "radius", Message: fmt.Sprintf("must be within 0..%g km", maxRadius)})
	}
	refresh, refreshErr := cfg.Duration("refresh", 10*time.Minute)
	if refreshErr != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: refreshErr.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: fmt.Sprintf("must be at least %s", minRefresh)})
	}
	span, err := cfg.Duration("span", 7*24*time.Hour)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "span", Message: err.Error()})
	} else if span < minSpan || span > maxSpan {
		errs = append(errs, plugin.ConfigError{Key: "span", Message: fmt.Sprintf("must be within %s..%s", minSpan, maxSpan)})
	}
	staleDefault := 3 * refresh
	if refreshErr != nil {
		staleDefault = 30 * time.Minute
	}
	staleAfter, err := cfg.Duration("stale_after", staleDefault)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
	} else if refreshErr == nil && staleAfter < refresh {
		errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
	}
	return errs
}

// ValidateConfig checks the fuel plugin config without network or state
// (ADR 0267).
func (f *fuel) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateFuelConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
