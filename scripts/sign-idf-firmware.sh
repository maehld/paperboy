#!/bin/sh
# Signs the own-family OTA images in a directory with the Ed25519 release key
# (ADR 0234). Each image gets <image>.manifest next to it. Factory images need
# no manifest and are skipped (ADR 0237).
#
#   scripts/sign-idf-firmware.sh <firmware-dir> [key-file]
#
# key-file defaults to $OTA_SIGNING_KEY_FILE. This script is for local signing
# and is not called by the release workflow, which signs in an isolated job
# without repository code (ADR 0255). The private key never enters the
# repository or the Paperboy server.
set -eu

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
	echo "usage: $0 <firmware-dir> [key-file]" >&2
	exit 2
fi

dir=$1
key=${2:-${OTA_SIGNING_KEY_FILE:-}}
if [ -z "$key" ]; then
	echo "no signing key: pass a key file or set OTA_SIGNING_KEY_FILE" >&2
	exit 2
fi
if [ ! -f "$key" ]; then
	echo "signing key file not found: $key" >&2
	exit 1
fi
if [ ! -d "$dir" ]; then
	echo "firmware directory not found: $dir" >&2
	exit 1
fi

# Resolve both paths before changing to the repository root, so relative paths
# from another working directory keep working.
dir=$(cd "$dir" && pwd -P)
key_dir=$(dirname "$key")
key_base=$(basename "$key")
key=$(cd "$key_dir" && pwd -P)/$key_base

root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root"

# The repository requires Go 1.27 (AGENTS.md); keep the toolchain explicit.
if [ -z "${GOTOOLCHAIN:-}" ]; then
	GOTOOLCHAIN=go1.27.0
	export GOTOOLCHAIN
fi

signed=0
for image in "$dir"/*-idf-*.bin; do
	if [ ! -f "$image" ]; then
		continue
	fi
	# Factory images flash over USB or a browser and need no OTA manifest
	# (ADR 0237).
	case "$image" in
	*-factory.bin) continue ;;
	esac
	go run ./server/cmd/ota-sign sign -key "$key" -image "$image"
	signed=$((signed + 1))
done
if [ "$signed" -eq 0 ]; then
	echo "no own-family images found in $dir" >&2
	exit 1
fi
