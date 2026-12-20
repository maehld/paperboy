#!/bin/sh
# Signs the own-family firmware images in a directory with the Ed25519 release
# key (ADR 0234). Each image gets <image>.manifest next to it.
#
#   scripts/sign-idf-firmware.sh <firmware-dir> [key-file]
#
# key-file defaults to $OTA_SIGNING_KEY_FILE. Release automation writes the
# GitHub Actions secret to a 0600 file outside the repository and passes that
# path. The private key never enters the repository or the Paperboy server.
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

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"

# The repository requires Go 1.27 (AGENTS.md); keep the toolchain explicit.
if [ -z "${GOTOOLCHAIN:-}" ]; then
	GOTOOLCHAIN=go1.27.0
	export GOTOOLCHAIN
fi

signed=0
for image in "$dir"/*-idf-v*.bin; do
	if [ ! -f "$image" ]; then
		continue
	fi
	go run ./server/cmd/ota-sign sign -key "$key" -image "$image"
	signed=$((signed + 1))
done
if [ "$signed" -eq 0 ]; then
	echo "no own-family images found in $dir" >&2
	exit 1
fi
