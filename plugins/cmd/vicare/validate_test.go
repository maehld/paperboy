package main

import (
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestValidateConfigNamesTheMissingCredential(t *testing.T) {
	err := (&vicare{}).ValidateConfig(plugin.Values{"client_id": "id", "email": "a@example.com"}, &plugin.Request{})
	errs, ok := err.(plugin.ConfigErrors)
	if !ok || len(errs) != 1 || errs[0].Key != "password" {
		t.Fatalf("errors = %#v, want one keyed password error", err)
	}
	if err := (&vicare{}).ValidateConfig(plugin.Values{"client_id": "id", "refresh_token": "tok"}, &plugin.Request{}); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}
