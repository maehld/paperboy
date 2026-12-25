package main

import "github.com/maehld/paperboy/sdk/plugin"

// validateTimetableConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateTimetableConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	if _, err := parseChildren(cfg["children"]); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "children", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the timetable plugin config without network or state
// (ADR 0267).
func (p *timetable) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateTimetableConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
