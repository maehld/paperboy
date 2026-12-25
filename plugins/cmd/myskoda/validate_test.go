package main

import (
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestValidateConfigReportsThePasswordKey(t *testing.T) {
	err := (&myskoda{}).ValidateConfig(plugin.Values{"email": "a@example.com", "vin": "TMBJB9NY5RF999999"}, &plugin.Request{})
	errs, ok := err.(plugin.ConfigErrors)
	if !ok || len(errs) != 1 || errs[0].Key != "password" {
		t.Fatalf("errors = %#v, want one keyed password error", err)
	}
	if err := (&myskoda{}).ValidateConfig(plugin.Values{"api_key": "k", "vin": "TMBJB9NY5RF999999"}, &plugin.Request{}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}
