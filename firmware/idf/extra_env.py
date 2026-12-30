# Keep the ESP-IDF build independent of the Python component manager: the
# firmware only uses ESP-IDF components and the vendored MIT components under
# components/, so there are no managed dependencies to resolve.
#
# Also inject PAPERBOY_FW_VERSION from VERSION, the single version source for
# the own firmware family (ADR 0235).
import os
import re

Import("env")

os.environ["IDF_COMPONENT_MANAGER"] = "0"


def read_version(project_dir):
    path = os.path.join(project_dir, "VERSION")
    with open(path, encoding="utf-8") as handle:
        version = handle.read().strip()
    main, separator, suffix = version.partition("-")
    parts = main.split(".")
    valid = len(parts) == 3 and all(
        part.isdigit() and len(part) <= 9 for part in parts
    )
    if separator:
        identifiers = suffix.split(".")
        valid = valid and all(
            identifier
            and len(identifier) <= 32
            and re.fullmatch(r"[0-9A-Za-z-]+", identifier)
            for identifier in identifiers
        )
    if not valid:
        raise RuntimeError(
            "%s: invalid firmware version %r (expected X.Y.Z[-prerelease])"
            % (path, version)
        )
    return version


def read_board(env):
    # One -DPAPERBOY_BOARD_<BOARD>=1 build flag selects the board in the C++
    # sources. The ESP-IDF CMake configure runs in a script context that does
    # not see CMake cache variables, so pass the selected board directory to
    # src/CMakeLists.txt through the environment as well.
    flags = " ".join(env.get("BUILD_FLAGS", []))
    boards = []
    if "PAPERBOY_BOARD_STICKY=1" in flags:
        boards.append("sticky")
    if "PAPERBOY_BOARD_E1001=1" in flags:
        boards.append("e1001")
    if "PAPERBOY_BOARD_E1003=1" in flags:
        boards.append("e1003")
    if "PAPERBOY_BOARD_ESP32_LCD2004=1" in flags:
        boards.append("esp32-lcd2004")
    if len(boards) != 1:
        raise RuntimeError(
            "select exactly one board with -DPAPERBOY_BOARD_STICKY=1, "
            "-DPAPERBOY_BOARD_E1001=1, -DPAPERBOY_BOARD_E1003=1 or "
            "-DPAPERBOY_BOARD_ESP32_LCD2004=1"
        )
    return boards[0]


os.environ["PAPERBOY_BOARD"] = read_board(env)

env.Append(
    BUILD_FLAGS=['-DPAPERBOY_FW_VERSION=\\"%s\\"' % read_version(env.subst("$PROJECT_DIR"))]
)
