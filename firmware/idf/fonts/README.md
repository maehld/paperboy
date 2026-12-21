# Fonts of the own firmware

The splash, update and setup screens use the typefaces of ADR 0095 and ADR 0098.
The rasterized glyphs are generated into C++ headers by
`scripts/gen-idf-fonts.py`; the build needs no font file at compile time.

| Face | Use | Source | Licence |
|---|---|---|---|
| Go Mono Bold | Paperboy wordmark and firmware version: base 84/36/30 px, E1003 210/90/75 px; version 40/28/22 px, E1003 100/70/55 px; onboarding values 36/44/15/108 px, E1003 90/110/38/270 px | `golang.org/x/image` v0.24.0, `font/gofont/ttfs/Go-Mono-Bold.ttf` | BSD-3-Clause, [`Go-Fonts-LICENSE`](Go-Fonts-LICENSE) |
| Inter | Setup instructions: Medium 24 px, E1003 60 px; onboarding title SemiBold 44 px opsz 28, E1003 110 px; labels and footer SemiBold 16/14 px, E1003 40/35 px; body Medium 21 px, E1003 53 px; badge Bold 20 px, E1003 50 px | Google Fonts `Inter[opsz,wght]` 4.001, weights 500/650/700, SHA-256 `29160a80ff49ddcab2c97711247e08b1fab27a484a329ce8b813d820dc559031` | SIL OFL 1.1, [`Inter-OFL.txt`](Inter-OFL.txt) |

The onboarding fonts carry only the glyphs their screens use: the wordmark,
version characters, hotspot characters, URL characters, MAC characters, the
pairing alphabet, the title characters and uppercase labels. The 36 px value
face carries the hotspot and URL characters because the Wi-Fi screen draws both
values with it. The setup text
screen and the instruction body keep the full printable ASCII set.

Run the generator from the repository root:

```sh
python3 scripts/gen-idf-fonts.py
```

It updates `src/core/font_go_mono_bold.h`, `src/core/font_inter_medium.h` and
`src/core/font_inter_setup.h`, their E1003 2.5x sets
`src/core/font_go_mono_bold_e1003.h`, `src/core/font_inter_medium_e1003.h` and
`src/core/font_inter_setup_e1003.h`, plus their metadata in
`src/core/font.h`. Inter is fetched once into `~/.cache/paperboy/Inter-4.001.ttf`;
the generator checks the pinned SHA-256.
