package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// parseXkcdConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func parseXkcdConfig(cfg plugin.Values) (mode string, number int, base string, refresh time.Duration, errs plugin.ConfigErrors) {
	// comic accepts a name or a number; the declaration names the string type,
	// so a numeric value is checked as its decimal spelling.
	check := plugin.Values{}
	for k, v := range cfg {
		check[k] = v
	}
	switch c := cfg["comic"].(type) {
	case float64:
		check["comic"] = strconv.Itoa(int(c))
	case int:
		check["comic"] = strconv.Itoa(c)
	}
	if errs = plugin.CheckConfig(check, configKeys); len(errs) > 0 {
		return "", 0, "", 0, errs
	}
	base = cfg.String("base", defaultBase)
	switch c := cfg["comic"].(type) {
	case nil:
		mode = "latest"
	case string:
		switch c {
		case "latest", "random":
			mode = c
		default:
			n, err := strconv.Atoi(c)
			if err != nil {
				errs = append(errs, plugin.ConfigError{Key: "comic", Message: fmt.Sprintf("expected latest, random or a number, got %q", c)})
				return "", 0, "", 0, errs
			}
			mode, number = "number", n
		}
	case float64:
		mode, number = "number", int(c)
	case int:
		mode, number = "number", c
	default:
		errs = append(errs, plugin.ConfigError{Key: "comic", Message: "expected latest, random or a number"})
		return "", 0, "", 0, errs
	}
	if mode == "number" && (number < 1 || number == missingComic) {
		errs = append(errs, plugin.ConfigError{Key: "comic", Message: fmt.Sprintf("%d does not exist", number)})
	}
	key, def := "refresh", time.Hour
	if mode == "random" {
		key, def = "rotate", 24*time.Hour
	}
	d, err := cfg.Duration(key, def)
	if err != nil {
		errs = append(errs, plugin.ConfigError{Key: key, Message: err.Error()})
	} else if d < time.Minute {
		errs = append(errs, plugin.ConfigError{Key: key, Message: "must be at least 1m"})
	}
	return mode, number, base, d, errs
}

// ValidateConfig checks the xkcd plugin config without network or state
// (ADR 0267).
func (x *xkcd) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if _, _, _, _, errs := parseXkcdConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
