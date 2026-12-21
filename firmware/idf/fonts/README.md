# Fonts of the own firmware

The splash, update and setup screens use the typefaces of ADR 0095 and ADR 0098.
The rasterized glyphs are generated into C++ headers by
`scripts/gen-idf-fonts.py`; the build needs no font file at compile time.

| Face | Use | Source | Licence |
|---|---|---|---|
| Go Mono Bold | Paperboy wordmark and firmware version: base 84/36 px, E1003 210/90 px; version 40/28 px, E1003 100/70 px | `golang.org/x/image` v0.24.0, `font/gofont/ttfs/Go-Mono-Bold.ttf` | BSD-3-Clause, [`Go-Fonts-LICENSE`](Go-Fonts-LICENSE) |
| Inter Medium | Setup instructions: base 24 px, E1003 60 px | Google Fonts `Inter[opsz,wght]` 4.001, wght 500, opsz 24, SHA-256 `29160a80ff49ddcab2c97711247e08b1fab27a484a329ce8b813d820dc559031` | SIL OFL 1.1, [`Inter-OFL.txt`](Inter-OFL.txt) |

Run the generator from the repository root:

```sh
python3 scripts/gen-idf-fonts.py
```

It updates `src/core/font_go_mono_bold.h`, `src/core/font_inter_medium.h` and
their E1003 2.5x sets `src/core/font_go_mono_bold_e1003.h` and
`src/core/font_inter_medium_e1003.h`, plus their metadata in
`src/core/font.h`. Inter is fetched once into `~/.cache/paperboy/Inter-4.001.ttf`;
the generator checks the pinned SHA-256.
