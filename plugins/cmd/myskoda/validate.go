package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/maehld/paperboy/sdk/plugin"
)

// validateMyskodaConfig holds the config rules shared by Configure and
// ValidateConfig (ADR 0267).
func validateMyskodaConfig(cfg plugin.Values) plugin.ConfigErrors {
	errs := plugin.CheckConfig(cfg, configKeys)
	if len(errs) > 0 {
		return errs
	}
	apiKey := strings.TrimSpace(cfg.String("api_key", ""))
	email := strings.TrimSpace(cfg.String("email", ""))
	password := cfg.String("password", "")
	account := false
	switch {
	case apiKey != "" && (email != "" || password != ""):
		errs = append(errs, plugin.ConfigError{Key: "api_key", Message: "use either api_key or email and password, not both"})
	case apiKey != "":
	case email != "" && password != "":
		account = true
	case email != "":
		errs = append(errs, plugin.ConfigError{Key: "password", Message: "is empty for the configured email"})
	case password != "":
		errs = append(errs, plugin.ConfigError{Key: "email", Message: "is empty for the configured password"})
	default:
		errs = append(errs, plugin.ConfigError{Key: "api_key", Message: "set api_key, or email and password"})
	}
	vin := strings.ToUpper(strings.TrimSpace(cfg.String("vin", "")))
	if len(vin) != 17 {
		errs = append(errs, plugin.ConfigError{Key: "vin", Message: fmt.Sprintf("expected 17 characters, got %d", len(vin))})
	}
	baseDefault := defaultBase
	if account {
		baseDefault = defaultLegacyBase
	}
	rawBase := strings.TrimRight(cfg.String("base", baseDefault), "/")
	if base, err := url.Parse(rawBase); err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		errs = append(errs, plugin.ConfigError{Key: "base", Message: "expected http(s)://host"})
	}
	if _, err := cfg.Duration("refresh", time.Hour); err != nil {
		errs = append(errs, plugin.ConfigError{Key: "refresh", Message: err.Error()})
	}
	return errs
}

// ValidateConfig checks the MyŠkoda plugin config without network or state
// (ADR 0267).
func (m *myskoda) ValidateConfig(cfg plugin.Values, _ *plugin.Request) error {
	if errs := validateMyskodaConfig(cfg); len(errs) > 0 {
		return errs
	}
	return nil
}
