#!/bin/sh
# Render the status bar message previews into docs/images/status-bar/.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
PREVIEW_DIR="$root/docs/images/status-bar" GOTOOLCHAIN="${GOTOOLCHAIN:-go1.27.0}" \
	go test ./server/internal/paperboy -run TestWriteStatusBarPreviews -count=1
