package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateFlightConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateFlightConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	lat, _, err := number(cfg, "lat")
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "lat", Message: err.Error()})
	} else if lat < -90 || lat > 90 {
		errs = append(errs, plugin.ConfigError{Key: "lat", Message: "must be within -90..90"})
	}
	lon, _, err := number(cfg, "lon")
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "lon", Message: err.Error()})
	} else if lon < -180 || lon > 180 {
		errs = append(errs, plugin.ConfigError{Key: "lon", Message: "must be within -180..180"})
	}
	radius := defaultRadius
	if v, ok, err := number(cfg, "radius"); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "radius", Message: err.Error()})
	} else if ok {
		radius = v
	}
	if radius <= 0 || radius > maxRadiusKM {
		errs = append(errs, plugin.ConfigError{Key: "radius", Message: fmt.Sprintf("must be within 0..%g km", maxRadiusKM)})
	}
	if _, err := parseLocations(cfg["locations"]); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "locations", Message: err.Error()})
	}
	rings := defaultRings
	if v, ok, err := integer(cfg, "rings"); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "rings", Message: err.Error()})
	} else if ok {
		rings = v
	}
	if rings < 1 || rings > maxRings {
		errs = append(errs, plugin.ConfigError{Key: "rings", Message: fmt.Sprintf("must be within 1..%d", maxRings)})
	}
	refresh, err := cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: "must be at least " + minRefresh.String()})
	}
	if err == nil {
		staleAfter, err := cfg.Duration("stale_after", 3*refresh)
		if err != nil {
			errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: err.Error()})
		} else if staleAfter < refresh {
			errs = append(errs, plugin.ConfigError{Key: "stale_after", Message: "must be at least refresh"})
		}
	}
	rawBase := strings.TrimSpace(cfg.String("base", defaultBase))
	if rawBase == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "must not be empty"})
	} else if u, err := url.Parse(rawBase); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected an http or https address"})
	}
	return errs
}

// ValidateConfig checks the flight plugin config without network or state
// (ADR 0267).
func (f *flight) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateFlightConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
