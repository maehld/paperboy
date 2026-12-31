package main

import "strings"

// wifiEscaper escapes the characters that separate fields in a WIFI: QR
// payload (ADR 0290).
var wifiEscaper = strings.NewReplacer(
	`\`, `\\`,
	`;`, `\;`,
	`,`, `\,`,
	`:`, `\:`,
	`"`, `\"`,
)

// wifiPayload builds the WIFI: payload for a network. The security is WPA,
// WEP or nopass; the password is omitted for nopass. A hidden network carries
// the optional H:true field.
func wifiPayload(ssid, password, security string, hidden bool) string {
	var b strings.Builder
	b.WriteString("WIFI:T:")
	b.WriteString(security)
	b.WriteString(";S:")
	b.WriteString(wifiEscaper.Replace(ssid))
	b.WriteString(";")
	if security != "nopass" {
		b.WriteString("P:")
		b.WriteString(wifiEscaper.Replace(password))
		b.WriteString(";")
	}
	if hidden {
		b.WriteString("H:true;")
	}
	b.WriteByte(';')
	return b.String()
}

// vcardEscaper escapes the special characters of a vCard value and turns
// line breaks into the literal \n of RFC 2426.
var vcardEscaper = strings.NewReplacer(
	`\`, `\\`,
	"\r\n", `\n`,
	"\r", `\n`,
	"\n", `\n`,
	`;`, `\;`,
	`,`, `\,`,
)

// contact is the data a contact QR code carries.
type contact struct {
	name  string
	org   string
	title string
	phone string
	email string
	url   string
}

// vcardPayload builds a vCard 3.0 for a contact. The full name fills both the
// structured N field and the FN display name. Optional fields appear only
// when set. Lines end with CRLF as the vCard specification asks.
func vcardPayload(c contact) string {
	var b strings.Builder
	line := func(s string) {
		b.WriteString(s)
		b.WriteString("\r\n")
	}
	esc := func(s string) string { return vcardEscaper.Replace(s) }
	name := esc(c.name)
	line("BEGIN:VCARD")
	line("VERSION:3.0")
	line("N:" + name + ";;;;")
	line("FN:" + name)
	if c.org != "" {
		line("ORG:" + esc(c.org))
	}
	if c.title != "" {
		line("TITLE:" + esc(c.title))
	}
	if c.phone != "" {
		line("TEL;TYPE=CELL:" + esc(c.phone))
	}
	if c.email != "" {
		line("EMAIL:" + esc(c.email))
	}
	if c.url != "" {
		line("URL:" + esc(c.url))
	}
	line("END:VCARD")
	return b.String()
}
