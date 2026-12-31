# 0290: A QR code plugin

- Status: Accepted, implemented
- Date: 2026-12-31
- Builds on: [ADR 0049](0049-plugin-widgets.md), [ADR 0055](0055-allowed-arg-values-and-gallery-form.md), [ADR 0151](0151-a-shared-design-language-for-plugin-widgets.md), [ADR 0280](0280-measure-widget-fit-sizes-in-the-editor.md)
- Answers: issue #1030

## Context

Paperboy displays information on e-paper panels. An operator wants a QR code so
that a phone can open a URL, join a guest Wi-Fi network, save a contact or read
a short text. A QR code needs no data source: its content is an argument of the
widget, like the date of the countdown.

The repository allows only a few Go dependencies. A QR encoder handles the
Reed-Solomon error correction, block layout, mask and format bits of the QR
standard. Writing one would add a large amount of delicate code for one
feature.

## Decision

1. **A separate, stateless plugin `qr`.** It needs no configuration, keeps no
   state and makes no network request. Its four widgets are for image
   displays. It is a plugin binary, not part of the built-in `paperboy` plugin,
   because every widget is a plugin and the built-in plugin owns Paperboy's own
   data.

2. **One widget per content type.** `text`, `url`, `wifi` and `contact` share
   only the optional arguments `label` and `ec`. Each widget declares only the
   arguments of its payload. A single widget with a `type` argument would show
   every content field in the editor and accept keys that do not belong to the
   selected type.

3. **The encoder is `rsc.io/qr` v0.2.0.** The module is pure Go, has no
   transitive dependencies and is BSD-3-Clause licensed. `qr.Encode` returns the
   module matrix for every QR version and every error correction level. The
   plugin draws that matrix in the panel palette, so the code stays black and
   white on gray panels. Its licence travels with the plugin zip.

4. **Payloads follow the common QR formats.** `text` and `url` encode their
   value as given. `wifi` builds the `WIFI:` payload with escaped `\ ; , : "`
   and an optional `H:true` field. `contact` builds a vCard 3.0 with `N`, `FN`
   and the optional organisation, title, phone, email and website. The default
   error correction level is `M`.

5. **The code stays readable.** The drawing keeps the four-module quiet zone
   and uses a whole number of pixels per module, at least two. The optional
   label uses the `Detail` role of the type scale. A label that does not fit is
   shortened or dropped before the code falls below the minimum module size. A
   cell that cannot hold the code reports `ErrTooSmall`.

6. **The widget reports completeness.** `RenderFit` reports complete only when
   the full label was drawn (ADR 0280). The editor can then measure the
   preferred size for a label. The protocol and the SDK do not change.

## Alternatives

- **A QR encoder in the repository:** rejected. It duplicates a standard
  encoder and adds the risk of a wrong Reed-Solomon or mask implementation.
- **One widget with a `type` argument:** rejected. The arguments of the four
  payloads do not overlap, and the editor shows static argument lists.
- **Part of the built-in plugin:** rejected. The built-in plugin serves
  Paperboy's own status and time values; content widgets are separate
  programs.
- **`github.com/skip2/go-qrcode`:** rejected. The repository is archived and
  returns ready-made images rather than the matrix.
- **`github.com/boombuler/barcode` or `github.com/yeqown/go-qrcode/v2`:** rejected.
  Both are larger than a single QR encoder and add functionality Paperboy does
  not use.

## Consequences

- The plugins module depends on `rsc.io/qr` v0.2.0. The plugin zip includes its
  licence.
- The plugin has no values for text pages. A text display cannot show a QR
  code.
- A code with a long payload needs a larger cell. At two pixels per module,
  version 10 needs at least 130 pixels per side including the quiet zone.
- The label is a caption only. The QR payload itself must contain the data a
  scanner needs.
