package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// magicSettings is the parsed config shared by Configure and ValidateConfig.
type magicSettings struct {
	base, mode                           string
	list, formats, rarities, types, sets []string
	rotate                               time.Duration
}

// parseMagicConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func parseMagicConfig(cfg plugin.Values) (magicSettings, plugin.ConfigErrors) {
	var s magicSettings
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return s, errs
	}
	s.base = strings.TrimRight(cfg.String("base", defaultBase), "/")
	if u, err := url.Parse(s.base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected http(s)://host/path"})
	}
	list, err := cardList(cfg["cards"])
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "cards", Message: err.Error()})
	}
	s.list = list
	s.mode = cfg.String("mode", "")
	if s.mode == "" {
		s.mode = "random"
		if len(list) > 0 {
			s.mode = "cards"
		}
	}
	switch s.mode {
	case "cards":
		if len(list) == 0 {
			errs = append(errs, plugin.ConfigError{Key: "cards", Message: "required when mode is cards"})
		}
	case "random":
		if len(list) > 0 {
			errs = append(errs, plugin.ConfigError{Key: "cards", Message: "only allowed in cards mode"})
		}
	default:
		errs = append(errs, plugin.ConfigError{Key: "mode", Message: fmt.Sprintf("%q: expected cards or random", s.mode)})
	}
	s.rotate, err = cfg.Duration("rotate", 24*time.Hour)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "rotate", Message: err.Error()})
	} else if s.rotate < time.Hour {
		errs = append(errs, plugin.ConfigError{Key: "rotate", Message: "must be at least 1h"})
	}
	sets, err := setList(cfg["sets"])
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "sets", Message: err.Error()})
	}
	s.sets = sets
	if s.mode == "cards" {
		for _, k := range []string{"formats", "rarities", "types", "sets"} {
			if len(cfg.Strings(k)) > 0 {
				errs = append(errs, plugin.ConfigError{Key: k, Message: "only applies to the random mode"})
			}
		}
	}
	s.formats = cfg.Strings("formats")
	s.rarities = cfg.Strings("rarities")
	s.types = cfg.Strings("types")
	return s, errs
}

// ValidateConfig checks the magic plugin config without network or state
// (ADR 0267).
func (m *magic) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if _, errs := parseMagicConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
