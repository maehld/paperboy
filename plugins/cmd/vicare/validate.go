package main

import (
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateVicareConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateVicareConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	clientID := strings.TrimSpace(cfg.String("client_id", ""))
	if clientID == "" {
		errs = append(errs, plugin.ConfigError{Key: "client_id", Message: "is empty"})
	}
	seedRefresh := strings.TrimSpace(cfg.String("refresh_token", ""))
	email := strings.TrimSpace(cfg.String("email", ""))
	password := cfg.String("password", "")
	switch {
	case email != "" && password == "":
		errs = append(errs, plugin.ConfigError{Key: "password", Message: "is empty for the configured email"})
	case email == "" && password != "":
		errs = append(errs, plugin.ConfigError{Key: "email", Message: "is empty for the configured password"})
	case seedRefresh == "" && password == "":
		errs = append(errs, plugin.ConfigError{Key: "refresh_token", Message: "is empty: run the plugin with -login, or set email and password"})
	}
	if _, err := cfg.Duration("refresh", 10*time.Minute); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the ViCare plugin config without network or state
// (ADR 0267).
func (v *vicare) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateVicareConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
