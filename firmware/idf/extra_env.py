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


env.Append(
    BUILD_FLAGS=['-DPAPERBOY_FW_VERSION=\\"%s\\"' % read_version(env.subst("$PROJECT_DIR"))]
)
