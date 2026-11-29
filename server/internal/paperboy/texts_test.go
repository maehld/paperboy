package paperboy

import "testing"

func TestLanguageFromEnv(t *testing.T) {
	cases := map[string]string{
		"de_DE.UTF-8": "de",
		"en_US.UTF-8": "en",
		"en_US:de":    "en",
		"fr_FR.UTF-8": "",
		"C":           "",
		"POSIX":       "",
		"":            "",
	}
	for value, want := range cases {
		if got := languageFromEnv(value); got != want {
			t.Fatalf("languageFromEnv(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestDetectLanguagePrefersEnvironment(t *testing.T) {
	t.Setenv("LANGUAGE", "en_US.UTF-8")
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "")
	if got := detectLanguage(); got != "en" {
		t.Fatalf("detectLanguage() = %q, want en", got)
	}
}

func TestTexts(t *testing.T) {
	deCfg, enCfg := &Config{Language: "de"}, &Config{Language: "en"}
	de, en := deCfg.texts(), enCfg.texts()
	if got := de.lowBattery(""); got != "Akku schwach – bitte laden" {
		t.Fatalf("german low battery without runtime: %q", got)
	}
	if got := de.lowBattery("~12 Tage"); got != "Akku schwach – bitte laden · noch ~12 Tage" {
		t.Fatalf("german low battery with runtime: %q", got)
	}
	if got := en.lowBattery(""); got != "Battery low – please charge" {
		t.Fatalf("english low battery without runtime: %q", got)
	}
	if got := en.lowBattery("~12 d"); got != "Battery low – please charge · ~12 d left" {
		t.Fatalf("english low battery with runtime: %q", got)
	}
	if title, line := de.criticalBattery(); title != "Akku fast leer" || line != "Bitte jetzt laden" {
		t.Fatalf("german critical battery: %q %q", title, line)
	}
	if title, line := en.criticalBattery(); title != "Battery almost empty" || line != "Please charge now" {
		t.Fatalf("english critical battery: %q %q", title, line)
	}
	if title, text := de.noPlan(); title != "Kein Plan konfiguriert" || text == "" {
		t.Fatalf("german no plan: %q %q", title, text)
	}
	if title, text := en.noPlan(); title != "No plan configured" || text == "" {
		t.Fatalf("english no plan: %q %q", title, text)
	}
	// The editor labels the empty device argument in the configured language
	// (ADR 0123).
	if got := de.deviceThatShows(); got != "das Gerät, das die Seite zeigt" {
		t.Fatalf("german empty device label: %q", got)
	}
	if got := en.deviceThatShows(); got != "the device that shows the page" {
		t.Fatalf("english empty device label: %q", got)
	}
}
