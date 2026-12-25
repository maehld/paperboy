package main

import (
	"testing"

	"github.com/maehld/paperboy/sdk/plugin"
)

func TestValidateConfigNeedsPasswordForCalDAV(t *testing.T) {
	err := (&calendarPlugin{}).ValidateConfig(plugin.Values{"caldav": "https://caldav.example", "user": "me"}, &plugin.Request{Timezone: "UTC"})
	errs, ok := err.(plugin.ConfigErrors)
	if !ok {
		t.Fatalf("error = %v, want ConfigErrors", err)
	}
	found := false
	for _, e := range errs {
		if e.Key == "password" {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %+v, want key password", errs)
	}
}
