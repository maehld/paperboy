# qr plugin

Draws QR codes from widget arguments: free text, a URL, a Wi-Fi network or a
contact card. The plugin needs no configuration and no network. Every content
type has its own widget, so the editor shows only the arguments that type uses.

## Screenshots

The example page `qr` with a Wi-Fi network, a URL, a contact and a text:

![The QR page](../images/plugins/qr/page-qr.png)

![The text QR widget](../images/plugins/qr/text.png)

![The URL QR widget](../images/plugins/qr/url.png)

![The Wi-Fi QR widget](../images/plugins/qr/wifi.png)

![The contact QR widget](../images/plugins/qr/contact.png)

## Configuration

None. Declare the plugin with an empty section:

```yaml
plugins:
  qr: {}
```

## Widgets

Every widget is for image displays and shares two optional arguments:

| Arg | Description |
|---|---|
| `label` | Caption below the code, optional |
| `ec` | Error correction level: `L` (7 %), `M` (15 %, default), `Q` (25 %) or `H` (30 %); higher levels tolerate more damage but make the code denser |

### `text`

Encodes literal text as UTF-8.

| Arg | Description |
|---|---|
| `text` | Required: text to encode |

```yaml
widget: qr/text
args: { text: "Hallo Paperboy!", label: "Text" }
```

### `url`

Encodes a URL exactly as given. The plugin adds no scheme.

| Arg | Description |
|---|---|
| `url` | Required: URL to encode |

```yaml
widget: qr/url
args: { url: "https://github.com/maehld/paperboy", label: "paperboy" }
```

### `wifi`

Encodes a `WIFI:` payload for a wireless network. The password is required
unless `security` is `nopass`. With `security: nopass`, the password must be
empty. The payload escapes the characters `\ ; , : "` in the network name and
password.

| Arg | Description |
|---|---|
| `ssid` | Required: network name |
| `password` | Network password; required unless `security` is `nopass` |
| `security` | `WPA` (default, covers WPA, WPA2 and WPA3), `WEP` or `nopass` |
| `hidden` | The network does not broadcast its name, default `false` |

```yaml
widget: qr/wifi
args: { ssid: Gaeste, password: willkommen, label: WLAN }
```

### `contact`

Encodes a vCard 3.0 contact. The full name fills both `N` and `FN`; optional
fields appear only when set. The payload escapes `\ ; ,` and line breaks.

| Arg | Description |
|---|---|
| `name` | Required: full name |
| `org` | Organisation, optional |
| `title` | Job title, optional |
| `phone` | Phone number, optional; written as `TEL;TYPE=CELL` |
| `email` | Email address, optional |
| `url` | Website, optional |

```yaml
widget: qr/contact
args:
  name: Anna Beispiel
  org: Paperboy
  phone: "+49 170 1234567"
  email: anna@example.com
  label: Kontakt
```

## Layout

The code fills the cell as large as possible. It keeps four modules of white
quiet zone around the symbol and uses a whole number of pixels per module, at
least two. The code is black on white and centred in the inner cell.

The optional label uses the `Detail` role of the page type scale and sits
centred below the code. A label that is too wide is shortened with an ellipsis.
The widget drops the label before the code falls below two pixels per module.
If the code itself cannot reach that size, the widget reports `ErrTooSmall`.

The widget reports completeness for the editor size probe
([ADR 0280](../adr/0280-measure-widget-fit-sizes-in-the-editor.md)). A render is
complete only when the full label was drawn. A dropped or shortened label
still renders the code, but reports incomplete.

## Refresh

The plugin has no data source, no state and no values for text pages. Every
result depends only on the widget arguments.

## Decisions

[ADR 0290](../adr/0290-a-qr-code-plugin.md) (separate plugin, four widgets,
`rsc.io/qr` encoder and layout).
