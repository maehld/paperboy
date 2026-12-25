package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// parseDexcomConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func parseDexcomConfig(cfg plugin.Values) (base, name, id, password, appID, region string,
	refresh time.Duration, unit string, set map[string]float64, errs plugin.ConfigErrors) {
	if errs = plugin.CheckConfig(cfg, configKeys); len(errs) > 0 {
		return
	}
	name = strings.TrimSpace(cfg.String("account_name", ""))
	id = strings.TrimSpace(cfg.String("account_id", ""))
	switch {
	case name == "" && id == "":
		errs = append(errs, plugin.ConfigError{Key: "account_name", Message: "required unless account_id is given"})
	case name != "" && id != "":
		errs = append(errs, plugin.ConfigError{Key: "account_id", Message: "give only one of account_name and account_id"})
	}
	if id != "" && !looksLikeGUID(id) {
		errs = append(errs, plugin.ConfigError{Key: "account_id", Message: "expected a GUID"})
	}
	password = cfg.String("password", "")
	if password == "" {
		errs = append(errs, plugin.ConfigError{Key: "password", Message: "empty"})
	}
	appID = strings.TrimSpace(cfg.String("app_id", ""))
	if !looksLikeGUID(appID) {
		errs = append(errs, plugin.ConfigError{Key: "app_id", Message: "expected the GUID of the app that created the share"})
	}
	region = strings.ToLower(strings.TrimSpace(cfg.String("region", "")))
	if found, ok := shareRegions[region]; !ok {
		errs = append(errs, plugin.ConfigError{Key: "region", Message: fmt.Sprintf("expected eu or us, got %q", region)})
	} else {
		base = found
	}
	if own := strings.TrimSpace(cfg.String("base", "")); own != "" {
		if u, err := url.Parse(own); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected http(s)://host"})
		} else {
			base = strings.TrimRight(own, "/")
		}
	}
	var err error
	refresh, err = cfg.Duration("refresh", defaultRefresh)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	} else if refresh < minRefresh {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: fmt.Sprintf("is below the minimum of %s", minRefresh)})
	}
	unit = strings.TrimSpace(cfg.String("unit", "auto"))
	switch unit {
	case "auto", "":
		unit = ""
	case unitMGDL, unitMMOL:
	default:
		errs = append(errs, plugin.ConfigError{Key: "unit", Message: fmt.Sprintf("expected auto, %s or %s, got %q", unitMGDL, unitMMOL, unit)})
	}
	set = map[string]float64{}
	for _, key := range []string{"urgent", "low", "high", "very_high", "tight_low", "tight_high", "min", "max"} {
		if _, ok := cfg[key]; !ok {
			continue
		}
		v := cfg.Float(key, 0)
		if v < 0 {
			errs = append(errs, plugin.ConfigError{Key: key, Message: fmt.Sprintf("%g is negative", v)})
		}
		set[key] = v
	}
	if err := apply(defaults(unitMGDL), set).check(); err != nil {
		errs = append(errs, plugin.ConfigError{Message: err.Error()})
	}
	return
}

// ValidateConfig checks the Dexcom plugin config without network or state
// (ADR 0267).
func (d *dexcom) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if _, _, _, _, _, _, _, _, _, errs := parseDexcomConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
