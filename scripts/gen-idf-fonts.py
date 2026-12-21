#!/usr/bin/env python3
"""Generate the bitmap fonts of the own ESP-IDF firmware status screens.

The header files under firmware/idf/src/core/ hold 2-bit coverage glyphs
(0 = transparent, 3 = full ink) for the lockup and firmware version in Go Mono
Bold (ADR 0095, 0098) and the setup instructions in Inter Medium. The build
needs no font rasterizer at compile time.

Run from the repository root:

    python3 scripts/gen-idf-fonts.py

Requires freetype-py. The Go Mono Bold face comes from the
golang.org/x/image v0.24.0 module cache; Inter is fetched once into
~/.cache/paperboy/Inter-4.001.ttf and checked against the pinned SHA-256.
"""

from __future__ import annotations

import hashlib
import os
import subprocess
import sys
import urllib.request
from pathlib import Path

import freetype

ROOT = Path(__file__).resolve().parent.parent
IDF_CORE = ROOT / "firmware" / "idf" / "src" / "core"

INTER_URL = (
    "https://github.com/google/fonts/raw/main/ofl/inter/Inter%5Bopsz%2Cwght%5D.ttf"
)
INTER_SHA256 = "29160a80ff49ddcab2c97711247e08b1fab27a484a329ce8b813d820dc559031"
INTER_CACHE = Path.home() / ".cache" / "paperboy" / "Inter-4.001.ttf"
INTER_SIZE = 24
INTER_WEIGHT = 500
INTER_OPSZ = 24
# The E1003 status screens use the 800 x 480 layout scaled by 2.5, matching
# its diagonal pixel count (BOARD_UI_SCALE_NUM / DEN in board_config.h).
E1003_SCALE_NUM = 5
E1003_SCALE_DEN = 2

VERSION_CHARS = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz.-"
WORDMARK = "paperboy"
PAIR_CODE_CHARS = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"


def charset(text: str) -> str:
    return "".join(sorted(set(text)))


HOTSPOT_CHARS = charset("paperboy-0123456789abcdef")
ADDRESS_CHARS = charset("http:/0123456789.")
# The Wi-Fi screen draws both the hotspot and the portal address with the value
# font, so its subset needs the union of the two character sets.
WIFI_VALUE_CHARS = charset(HOTSPOT_CHARS + ADDRESS_CHARS)
MAC_CHARS = charset("MAC 0123456789ABCDEF:")
TITLE_CHARS = charset("Connect Wi-FiSet Paperboy addressPair this display")
LABEL_CHARS = charset("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 -:")
ASCII_CHARS = "".join(chr(code) for code in range(32, 127))
BADGE_CHARS = "0123456789"


def scaled(size: int, num: int, den: int) -> int:
    return (size * num + den // 2) // den


def go_mono_bold() -> Path:
    override = os.environ.get("GO_MONO_BOLD")
    if override:
        path = Path(override)
        if not path.is_file():
            raise SystemExit(f"Go Mono Bold not found: {path}")
        return path
    try:
        cache = subprocess.check_output(["go", "env", "GOMODCACHE"], text=True).strip()
    except (OSError, subprocess.CalledProcessError):
        cache = str(Path.home() / "go" / "pkg" / "mod")
    path = (
        Path(cache)
        / "golang.org"
        / "x"
        / "image@v0.24.0"
        / "font"
        / "gofont"
        / "ttfs"
        / "Go-Mono-Bold.ttf"
    )
    if not path.is_file():
        raise SystemExit(
            "Go Mono Bold not found in the module cache; run a Go build once or "
            f"set GO_MONO_BOLD (looked at {path})"
        )
    return path


def inter_medium() -> Path:
    override = os.environ.get("INTER_FONT")
    path = Path(override) if override else INTER_CACHE
    if not path.is_file():
        if override:
            raise SystemExit(f"Inter font not found: {path}")
        path.parent.mkdir(parents=True, exist_ok=True)
        print(f"downloading {INTER_URL}", file=sys.stderr)
        with urllib.request.urlopen(INTER_URL, timeout=60) as response:
            data = response.read()
        if hashlib.sha256(data).hexdigest() != INTER_SHA256:
            raise SystemExit(f"downloaded Inter font does not match SHA-256 {INTER_SHA256}")
        path.write_bytes(data)
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    if digest != INTER_SHA256:
        raise SystemExit(f"{path}: SHA-256 {digest} does not match {INTER_SHA256}")
    return path


def make_face(path: Path, size: int, variations: list[float] | None = None) -> freetype.Face:
    face = freetype.Face(str(path))
    if variations:
        face.set_var_design_coords(variations)
    face.set_pixel_sizes(0, size)
    return face


def pack_glyph(face: freetype.Face, ch: str) -> dict:
    face.load_char(ch, freetype.FT_LOAD_RENDER | freetype.FT_LOAD_TARGET_NORMAL)
    glyph = face.glyph
    bitmap = glyph.bitmap
    width = int(bitmap.width)
    height = int(bitmap.rows)
    if not (0 <= width <= 255 and 0 <= height <= 255):
        raise SystemExit(f"glyph {ch!r} has invalid size {width}x{height}")
    left = int(glyph.bitmap_left)
    top = int(glyph.bitmap_top)
    advance = int(round(glyph.advance.x / 64.0))
    if not (-32768 <= left <= 32767 and -32768 <= top <= 32767 and 0 <= advance <= 65535):
        raise SystemExit(f"glyph {ch!r} metrics out of range: {left}, {top}, {advance}")
    row_bytes = (width + 3) // 4
    data = bytearray(row_bytes * height)
    buffer = bytes(bitmap.buffer)
    pitch = int(bitmap.pitch)
    for y in range(height):
        row_start = y * pitch
        for x in range(width):
            coverage = buffer[row_start + x]
            if coverage < 8:
                level = 0
            else:
                level = min(3, (coverage * 3 + 127) // 255)
            if level:
                pos = y * row_bytes + (x // 4)
                shift = 6 - (x % 4) * 2
                data[pos] |= level << shift
    return {
        "ch": ch,
        "width": width,
        "height": height,
        "left": left,
        "top": top,
        "advance": advance,
        "data": bytes(data),
    }


def emit_font(out: list[str], symbol: str, face: freetype.Face, chars: str) -> None:
    glyphs = [pack_glyph(face, ch) for ch in chars]
    data = bytearray()
    entries = []
    for glyph in glyphs:
        offset = len(data)
        data += glyph["data"]
        entries.append((glyph, offset))
    ascent = int(round(face.size.ascender / 64.0))
    if not 0 <= ascent <= 65535:
        raise SystemExit(f"{symbol}: ascent {ascent} out of range")
    out.append(f"// {symbol}: {len(entries)} glyphs, {len(data)} bytes")
    out.append(f"static const uint8_t {symbol.upper()}_DATA[] = {{")
    if data:
        for i in range(0, len(data), 16):
            chunk = ", ".join(f"0x{b:02x}" for b in data[i : i + 16])
            out.append(f"  {chunk},")
    out.append("};")
    out.append(f"static const PbFontGlyph {symbol.upper()}_GLYPHS[] = {{")
    for glyph, offset in entries:
        code = ord(glyph["ch"])
        comment = glyph["ch"].replace("\\", "\\\\").replace("*/", "* /")
        out.append(
            f"  {{{code}, {glyph['width']}, {glyph['height']}, {glyph['left']}, "
            f"{glyph['top']}, {glyph['advance']}, {offset}}}, // '{comment}'"
        )
    out.append("};")
    out.append(
        f"inline const PbFont {symbol} = {{{symbol.upper()}_GLYPHS, "
        f"sizeof({symbol.upper()}_GLYPHS) / sizeof({symbol.upper()}_GLYPHS[0]), "
        f"{symbol.upper()}_DATA, {ascent}}};"
    )
    out.append("")


def write_header(path: Path, comment: str, include: bool, fonts: list[tuple[str, Path, int, list[float] | None, str]]) -> None:
    out = [
        "// Generated by scripts/gen-idf-fonts.py. Do not edit.",
        comment,
        "#pragma once",
        "",
        "#include <cstdint>",
    ]
    if include:
        out.append("")
        out.append('#include "font.h"')
    out.append("")
    for symbol, font_path, size, variations, chars in fonts:
        face = make_face(font_path, size, variations)
        emit_font(out, symbol, face, chars)
    path.write_text("\n".join(out), encoding="utf-8")
    print(f"wrote {path.relative_to(ROOT)}")


def main() -> int:
    mono = go_mono_bold()
    inter = inter_medium()
    go_mono_fonts = [
        ("pb_font_wordmark_large", mono, 84, None, WORDMARK),
        ("pb_font_wordmark_small", mono, 36, None, WORDMARK),
        ("pb_font_setup_wordmark", mono, 30, None, WORDMARK),
        ("pb_font_version_large", mono, 40, None, VERSION_CHARS),
        ("pb_font_version_small", mono, 28, None, VERSION_CHARS),
        ("pb_font_setup_version", mono, 22, None, VERSION_CHARS),
        ("pb_font_setup_value", mono, 36, None, WIFI_VALUE_CHARS),
        ("pb_font_setup_address", mono, 44, None, ADDRESS_CHARS),
        ("pb_font_setup_mac", mono, 15, None, MAC_CHARS),
        ("pb_font_setup_code", mono, 108, None, PAIR_CODE_CHARS),
    ]
    inter_fonts = [
        (
            "pb_font_setup",
            inter,
            INTER_SIZE,
            [float(INTER_OPSZ), float(INTER_WEIGHT)],
            ASCII_CHARS,
        ),
    ]
    inter_setup_fonts = [
        ("pb_font_setup_title", inter, 44, [28.0, 650.0], TITLE_CHARS),
        ("pb_font_setup_label", inter, 16, [24.0, 650.0], LABEL_CHARS),
        ("pb_font_setup_footer", inter, 14, [24.0, 650.0], LABEL_CHARS),
        ("pb_font_setup_body", inter, 21, [24.0, 500.0], ASCII_CHARS),
        ("pb_font_setup_badge", inter, 20, [24.0, 700.0], BADGE_CHARS),
    ]

    def scaled_fonts(fonts):
        return [
            (symbol, path, scaled(size, E1003_SCALE_NUM, E1003_SCALE_DEN), variations, chars)
            for symbol, path, size, variations, chars in fonts
        ]

    write_header(
        IDF_CORE / "font_go_mono_bold.h",
        "// Go Mono Bold glyphs of the Paperboy lockup, firmware version and\n"
        "// onboarding setup screens (ADR 0098).\n"
        "// Licence: firmware/idf/fonts/Go-Fonts-LICENSE.",
        True,
        go_mono_fonts,
    )
    write_header(
        IDF_CORE / "font_go_mono_bold_e1003.h",
        "// Go Mono Bold glyphs of the Paperboy lockup, firmware version and\n"
        "// onboarding setup screens (ADR 0098), scaled 2.5x for the E1003 status\n"
        "// screens.\n"
        "// Licence: firmware/idf/fonts/Go-Fonts-LICENSE.",
        True,
        scaled_fonts(go_mono_fonts),
    )
    write_header(
        IDF_CORE / "font_inter_medium.h",
        "// Inter Medium setup instructions at 24 px (ADR 0098).\n"
        "// Licence: firmware/idf/fonts/Inter-OFL.txt.",
        True,
        inter_fonts,
    )
    write_header(
        IDF_CORE / "font_inter_medium_e1003.h",
        "// Inter Medium setup instructions at 60 px (ADR 0098), scaled 2.5x for\n"
        "// the E1003 status screens.\n"
        "// Licence: firmware/idf/fonts/Inter-OFL.txt.",
        True,
        scaled_fonts(inter_fonts),
    )
    write_header(
        IDF_CORE / "font_inter_setup.h",
        "// Inter glyphs of the onboarding setup screens (ADR 0098).\n"
        "// Licence: firmware/idf/fonts/Inter-OFL.txt.",
        True,
        inter_setup_fonts,
    )
    write_header(
        IDF_CORE / "font_inter_setup_e1003.h",
        "// Inter glyphs of the onboarding setup screens (ADR 0098), scaled 2.5x\n"
        "// for the E1003 status screens.\n"
        "// Licence: firmware/idf/fonts/Inter-OFL.txt.",
        True,
        scaled_fonts(inter_setup_fonts),
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
