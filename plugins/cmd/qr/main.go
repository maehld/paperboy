// Command qr is a Paperboy plugin (ADR 0049, ADR 0290) that draws QR codes
// from widget arguments: free text, a URL, a Wi-Fi network or a contact card.
// It needs no configuration and no network. Every content type has its own
// widget, so the editor shows only the arguments that type uses.
//
//	plugins:
//	  qr: {}
//
//	pages/gaeste.yaml:
//	  layout:
//	    widget: qr/wifi
//	    args: { ssid: Gaeste, password: willkommen, label: WLAN }
package main

import (
	"errors"
	"fmt"
	"image"
	"strings"

	qrcode "rsc.io/qr"

	"github.com/maehld/paperboy/sdk/plugin"
)

func main() { plugin.Serve(qrPlugin{}) }

// qrPlugin implements plugin.Handler and plugin.FitRenderer.
type qrPlugin struct{}

var (
	_ plugin.Handler     = qrPlugin{}
	_ plugin.FitRenderer = qrPlugin{}
)

const defaultEC = "M"

// ecLevels maps the error correction argument to the encoder levels.
var ecLevels = map[string]qrcode.Level{
	"L": qrcode.L,
	"M": qrcode.M,
	"Q": qrcode.Q,
	"H": qrcode.H,
}

var ecArg = plugin.Arg{
	Type:    "string",
	Default: defaultEC,
	Enum:    []any{"L", "M", "Q", "H"},
	EnumLabels: map[string]string{
		"L": "L (7 % recovery)",
		"M": "M (15 % recovery)",
		"Q": "Q (25 % recovery)",
		"H": "H (30 % recovery)",
	},
	Description: "error correction level; higher levels survive more damage but make the code denser",
}

var labelArg = plugin.Arg{
	Type:        "string",
	Description: "caption below the code; optional",
}

// withCommon adds the label and error correction arguments to a widget.
func withCommon(own map[string]plugin.Arg) map[string]plugin.Arg {
	out := make(map[string]plugin.Arg, len(own)+2)
	for k, v := range own {
		out[k] = v
	}
	out["label"] = labelArg
	out["ec"] = ecArg
	return out
}

var widgetArgs = map[string]map[string]plugin.Arg{
	"text": withCommon(map[string]plugin.Arg{
		"text": {
			Type:        "string",
			Required:    true,
			Description: "text to encode",
		},
	}),
	"url": withCommon(map[string]plugin.Arg{
		"url": {
			Type:        "string",
			Required:    true,
			Description: "URL to encode",
		},
	}),
	"wifi": withCommon(map[string]plugin.Arg{
		"ssid": {
			Type:        "string",
			Required:    true,
			Description: "network name (SSID)",
		},
		"password": {
			Type:        "string",
			Description: "network password; omit for security nopass",
		},
		"security": {
			Type:        "string",
			Default:     "WPA",
			Enum:        []any{"WPA", "WEP", "nopass"},
			Description: "network security: WPA, WEP or nopass",
		},
		"hidden": {
			Type:        "bool",
			Description: "the network does not broadcast its name",
		},
	}),
	"contact": withCommon(map[string]plugin.Arg{
		"name": {
			Type:        "string",
			Required:    true,
			Description: "full name",
		},
		"org": {
			Type:        "string",
			Description: "organisation; optional",
		},
		"title": {
			Type:        "string",
			Description: "job title; optional",
		},
		"phone": {
			Type:        "string",
			Description: "phone number; optional",
		},
		"email": {
			Type:        "string",
			Description: "email address; optional",
		},
		"url": {
			Type:        "string",
			Description: "website; optional",
		},
	}),
}

func (qrPlugin) Describe() plugin.Description {
	return plugin.Description{
		Title:   "QR code",
		Version: version(),
		Widgets: []plugin.WidgetInfo{
			{Widget: "text", Title: "Text as QR code", Kinds: []string{plugin.KindImage}, Args: widgetArgs["text"]},
			{Widget: "url", Title: "URL as QR code", Kinds: []string{plugin.KindImage}, Args: widgetArgs["url"]},
			{Widget: "wifi", Title: "Wi-Fi as QR code", Kinds: []string{plugin.KindImage}, Args: widgetArgs["wifi"]},
			{Widget: "contact", Title: "Contact as QR code", Kinds: []string{plugin.KindImage}, Args: widgetArgs["contact"]},
		},
	}
}

// Configure accepts an empty config section: every input is a widget
// argument (ADR 0290).
func (qrPlugin) Configure(plugin.Values, *plugin.Request) error { return nil }

// ValidateConfig accepts an empty config section (ADR 0267).
func (qrPlugin) ValidateConfig(plugin.Values, *plugin.Request) error { return nil }

// content is the encoded payload and the caption of one widget.
type content struct {
	text  string
	label string
	ec    qrcode.Level
}

// argsFor validates the widget arguments and builds its payload.
func argsFor(w plugin.WidgetRequest) (content, error) {
	known, ok := widgetArgs[w.Widget]
	if !ok {
		return content{}, fmt.Errorf("%w %q", plugin.ErrUnknownWidget, w.Widget)
	}
	a := w.Arg()
	if err := a.Check(known); err != nil {
		return content{}, err
	}
	var text string
	switch w.Widget {
	case "text":
		text = a.String("text", "")
		if strings.TrimSpace(text) == "" {
			return content{}, errors.New("text: empty")
		}
	case "url":
		text = a.String("url", "")
		if strings.TrimSpace(text) == "" {
			return content{}, errors.New("url: empty")
		}
	case "wifi":
		ssid := a.String("ssid", "")
		if ssid == "" {
			return content{}, errors.New("ssid: empty")
		}
		security := a.String("security", "WPA")
		password := a.String("password", "")
		if security == "nopass" && password != "" {
			return content{}, errors.New("password must be empty when security is nopass")
		}
		if security != "nopass" && password == "" {
			return content{}, errors.New("password is required when security is not nopass")
		}
		text = wifiPayload(ssid, password, security, a.Bool("hidden", false))
	case "contact":
		name := strings.TrimSpace(a.String("name", ""))
		if name == "" {
			return content{}, errors.New("name: empty")
		}
		text = vcardPayload(contact{
			name:  name,
			org:   strings.TrimSpace(a.String("org", "")),
			title: strings.TrimSpace(a.String("title", "")),
			phone: strings.TrimSpace(a.String("phone", "")),
			email: strings.TrimSpace(a.String("email", "")),
			url:   strings.TrimSpace(a.String("url", "")),
		})
	}
	level, ok := ecLevels[a.String("ec", defaultEC)]
	if !ok {
		return content{}, fmt.Errorf("ec: unknown error correction level %q", a.String("ec", defaultEC))
	}
	return content{
		text:  text,
		label: strings.TrimSpace(a.String("label", "")),
		ec:    level,
	}, nil
}

// Render draws one QR code.
func (qrPlugin) Render(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) error {
	_, err := drawQR(req, w, img)
	return err
}

// RenderFit draws the widget and reports whether the full label was drawn
// (ADR 0280). A smaller code without the caption is still a usable widget.
func (qrPlugin) RenderFit(req *plugin.Request, w plugin.WidgetRequest, img *image.Paletted) (bool, bool, error) {
	complete, err := drawQR(req, w, img)
	if err != nil {
		return false, false, err
	}
	return complete, true, nil
}
