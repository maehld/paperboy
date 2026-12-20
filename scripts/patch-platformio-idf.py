#!/usr/bin/env python3
"""Patch PlatformIO's espressif32 6.13.0 platform package list for CI.

The platform marks toolchain-riscv32-esp as a required package for every
ESP32-S2/S3 environment, even when the project has no ULP code and builds only
for Xtensa. The CI cache then carries a 2.4 GB toolchain that no build step
uses. This script limits the forced RISC-V toolchain to RISC-V targets and
projects with a ULP directory. It refuses any platform version other than
6.13.0 and fails if the expected source block is missing (ADR 0235).

Usage: scripts/patch-platformio-idf.py [platform-dir]
"""

import json
import os
import sys
from pathlib import Path

EXPECTED_PLATFORM = "6.13.0"
SENTINEL = "# Paperboy CI: RISC-V toolchain"

ORIGINAL = """        if mcu in ("esp32s2", "esp32s3", "esp32c3", "esp32c6"):
            # RISC-V based toolchain for ESP32C3, ESP32C6 ESP32S2, ESP32S3 ULP
            self.packages["toolchain-riscv32-esp"]["optional"] = False
"""

PATCHED = """        if mcu in ("esp32c3", "esp32c6") or os.path.isdir("ulp"):
            # Paperboy CI: RISC-V toolchain
            # A plain ESP32-S3 build has no RISC-V code; RISC-V targets and the
            # S2/S3 ULP still need this toolchain.
            self.packages["toolchain-riscv32-esp"]["optional"] = False
"""


def main() -> int:
    if len(sys.argv) > 2:
        print(f"usage: {sys.argv[0]} [platform-dir]", file=sys.stderr)
        return 2
    if len(sys.argv) == 2:
        platform_dir = Path(sys.argv[1])
    else:
        core_dir = Path(os.environ.get("PLATFORMIO_CORE_DIR", Path.home() / ".platformio"))
        platform_dir = core_dir / "platforms" / "espressif32"

    manifest_path = platform_dir / "platform.json"
    source_path = platform_dir / "platform.py"
    if not manifest_path.is_file() or not source_path.is_file():
        print(f"espressif32 platform not found at {platform_dir}", file=sys.stderr)
        return 1

    version = json.loads(manifest_path.read_text(encoding="utf-8")).get("version")
    if version != EXPECTED_PLATFORM:
        print(
            f"unexpected espressif32 version {version!r} at {platform_dir}; "
            f"this patch is written for {EXPECTED_PLATFORM} (ADR 0235)",
            file=sys.stderr,
        )
        return 1

    source = source_path.read_bytes().decode("utf-8")
    newline = "\r\n" if "\r\n" in source else "\n"
    normalized = source.replace("\r\n", "\n")
    if SENTINEL in normalized:
        print(f"{source_path}: already patched")
        return 0

    occurrences = normalized.count(ORIGINAL)
    if occurrences != 1:
        print(
            f"{source_path}: expected one RISC-V package block, found {occurrences}; "
            "review scripts/patch-platformio-idf.py (ADR 0235)",
            file=sys.stderr,
        )
        return 1

    patched = normalized.replace(ORIGINAL, PATCHED)
    if newline != "\n":
        patched = patched.replace("\n", newline)
    source_path.write_bytes(patched.encode("utf-8"))
    print(f"{source_path}: patched")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
