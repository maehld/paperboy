package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// pokedexSettings is the parsed config shared by Configure and ValidateConfig.
type pokedexSettings struct {
	base, fixed string
	rotate      time.Duration
	candidates  []int
}

// parsePokedexConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func parsePokedexConfig(cfg plugin.Values) (pokedexSettings, plugin.ConfigErrors) {
	var s pokedexSettings
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return s, errs
	}
	s.base = strings.TrimRight(cfg.String("base", defaultBase), "/")
	if u, err := url.Parse(s.base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected http(s)://host/path"})
	}
	s.fixed = strings.ToLower(strings.TrimSpace(cfg.String("pokemon", "")))
	mode := cfg.String("mode", "")
	if mode == "" {
		mode = "random"
		if s.fixed != "" {
			mode = "fixed"
		}
	}
	switch mode {
	case "fixed":
		if s.fixed == "" {
			errs = append(errs, plugin.ConfigError{Key: "pokemon", Message: "required when mode is fixed"})
		} else if strings.ContainsAny(s.fixed, "/?# ") {
			errs = append(errs, plugin.ConfigError{Key: "pokemon", Message: fmt.Sprintf("%q: expected a name or a number", s.fixed)})
		}
	case "random":
		s.fixed = ""
	default:
		errs = append(errs, plugin.ConfigError{Key: "mode", Message: fmt.Sprintf("%q: expected fixed or random", mode)})
	}
	var err error
	s.rotate, err = cfg.Duration("rotate", 24*time.Hour)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "rotate", Message: err.Error()})
	} else if s.rotate < time.Hour {
		errs = append(errs, plugin.ConfigError{Key: "rotate", Message: "must be at least 1h"})
	}
	gens, err := generationList(cfg["generations"])
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: "generations", Message: err.Error()})
	}
	if len(gens) > 0 {
		for _, n := range gens {
			for id := generations[n-1][0]; id <= generations[n-1][1]; id++ {
				s.candidates = append(s.candidates, id)
			}
		}
	} else {
		for id := 1; id <= generations[len(generations)-1][1]; id++ {
			s.candidates = append(s.candidates, id)
		}
	}
	return s, errs
}

// ValidateConfig checks the pokedex plugin config without network or state
// (ADR 0267).
func (p *pokedex) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if _, errs := parsePokedexConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
