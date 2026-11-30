package paperboy

// texts holds the built-in image texts for one language (ADR 0033).
type texts struct {
	language string
}

// variant picks the German or English text.
func (t texts) variant(de, en string) string {
	if t.language == "en" {
		return en
	}
	return de
}

func (t texts) noPlan() (string, string) {
	return t.variant(
			"Kein Plan konfiguriert",
			"No plan configured",
		), t.variant(
			"Für dieses Gerät ist in der Konfiguration kein Plan hinterlegt.",
			"No plan is configured for this device.",
		)
}

func (t texts) planMissing() string {
	return t.variant("Plan fehlt", "Plan missing")
}

// deviceThatShows is the editor's label for an empty device argument: the
// widget then shows the device that renders the page (ADR 0123).
func (t texts) deviceThatShows() string {
	return t.variant("das Gerät, das die Seite zeigt", "the device that shows the page")
}

func (t texts) noFittingPage(profile string) (string, string) {
	return t.variant("Keine passende Seite", "No matching page"),
		t.variant("Dieser Plan hat keine Seite für "+profile+".", "This plan has no page for "+profile+".")
}

func (t texts) pageError(name string) string {
	return t.variant("Seite ", "Page ") + name
}

// lowBattery is the bar on a plan page. The remaining runtime is the estimate
// of the battery history (ADR 0184); the bar leaves it out while there is none.
func (t texts) lowBattery(rest string) string {
	text := t.variant("Akku schwach – bitte laden", "Battery low – please charge")
	if rest == "" {
		return text
	}
	return text + t.variant(" – noch ", " – ") + rest + t.variant("", " left")
}

// actionTooSmall is the tile of a cell that cannot hold its options (ADR 0162).
func (t texts) actionTooSmall() string { return t.variant("Feld zu klein", "Cell too small") }

// actionFailed is the banner of a failed widget action (ADR 0162).
func (t texts) actionFailed(reason string) string {
	text := t.variant("Aktion fehlgeschlagen", "Action failed")
	if reason != "" {
		text += ": " + reason
	}
	return text
}

func (t texts) criticalBattery() (string, string) {
	return t.variant("Akku fast leer", "Battery almost empty"),
		t.variant("Bitte jetzt laden", "Please charge now")
}
