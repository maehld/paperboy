package main

import (
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestValidateConfigNamesTheAccountKey(t *testing.T) {
	err := (&dexcom{}).ValidateConfig(plugin.Values{"password": "pw", "app_id": testAppID, "region": "eu"}, &plugin.Request{})
	errs, ok := err.(plugin.ConfigErrors)
	if !ok || len(errs) != 1 || errs[0].Key != "account_name" {
		t.Fatalf("errors = %#v, want one keyed account_name error", err)
	}
}
