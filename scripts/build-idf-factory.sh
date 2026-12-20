#!/bin/sh
# Builds one merged factory image for an own-family ESP-IDF board: bootloader,
# partition table, OTA data and app in one file for USB or browser flashing.
#
#   scripts/build-idf-factory.sh [--no-build] [-o <file>] [env]
#
# env defaults to sticky. The script reads the version from firmware/idf/VERSION
# and the partition offsets from firmware/idf/partitions.csv. Without --no-build
# it runs PlatformIO first. The default output is
# firmware/idf/.pio/build/<env>/<hardware>-idf-v<version>-factory.bin.
set -eu

usage() {
	cat <<'EOF'
usage: scripts/build-idf-factory.sh [--no-build] [-o <file>] [env]

Builds a merged ESP32-S3 factory image for an own-firmware environment. The
image carries the bootloader at 0x0, the partition table at 0x8000, the OTA data
at its partition offset and the app at the ota_0 offset.

  --no-build    reuse firmware/idf/.pio/build/<env> without running PlatformIO
  -o, --output  write the image to <file> instead of the default path
  -h, --help    show this help

env defaults to sticky (firmware/idf/platformio.ini [env:<env>]).
EOF
}

root=$(cd "$(dirname "$0")/.." && pwd -P)
idf="$root/firmware/idf"
target_env=sticky
output=
build=1
env_set=0

while [ "$#" -gt 0 ]; do
	case "$1" in
	--no-build)
		build=0
		shift
		;;
	-o | --output)
		if [ "$#" -lt 2 ] || [ -z "$2" ]; then
			echo "missing value for $1" >&2
			usage >&2
			exit 2
		fi
		output=$2
		shift 2
		;;
	-h | --help)
		usage
		exit 0
		;;
	-*)
		echo "unknown option: $1" >&2
		usage >&2
		exit 2
		;;
	*)
		if [ "$env_set" -eq 1 ]; then
			echo "more than one environment given" >&2
			usage >&2
			exit 2
		fi
		target_env=$1
		env_set=1
		shift
		;;
	esac
done

if ! grep -q "^\[env:${target_env}\]" "$idf/platformio.ini"; then
	echo "environment not found in firmware/idf/platformio.ini: $target_env" >&2
	exit 1
fi

board_header="$idf/src/boards/$target_env/board_config.h"
if [ ! -f "$board_header" ]; then
	echo "no board directory for environment: $target_env" >&2
	exit 1
fi
hardware=$(sed -n 's/^#define PAPERBOY_HARDWARE "\([^"]*\)".*/\1/p' "$board_header" | head -n 1)
if [ -z "$hardware" ]; then
	echo "no PAPERBOY_HARDWARE define in $board_header" >&2
	exit 1
fi

mcu=$(sed -n 's/^[[:space:]]*board_build\.mcu[[:space:]]*=[[:space:]]*//p' "$idf/platformio.ini" |
	head -n 1 | tr -d '[:space:]')
if [ "$mcu" != esp32s3 ]; then
	echo "unsupported MCU '$mcu' for factory merge; this script handles esp32s3 (0x0 bootloader)" >&2
	exit 1
fi

version=$(tr -d '[:space:]' < "$idf/VERSION")
if [ -z "$version" ]; then
	echo "no version in firmware/idf/VERSION" >&2
	exit 1
fi

if [ "$build" -eq 1 ]; then
	echo "building $target_env ($hardware $version)" >&2
	pio run -d "$idf" -e "$target_env"
fi

build_dir="$idf/.pio/build/$target_env"
bootloader="$build_dir/bootloader.bin"
partitions="$build_dir/partitions.bin"
ota_data="$build_dir/ota_data_initial.bin"
app="$build_dir/firmware.bin"
flasher_args="$build_dir/flasher_args.json"
for file in "$bootloader" "$partitions" "$ota_data" "$app" "$flasher_args"; do
	if [ ! -f "$file" ]; then
		echo "missing build output: $file (build without --no-build first)" >&2
		exit 1
	fi
done

ota_offset=$(awk -F, '
	$1 ~ /^[[:space:]]*otadata[[:space:]]*$/ {
		gsub(/[[:space:]]/, "", $4)
		print $4
		exit
	}
' "$idf/partitions.csv")
app_offset=$(awk -F, '
	$1 ~ /^[[:space:]]*ota_0[[:space:]]*$/ {
		gsub(/[[:space:]]/, "", $4)
		print $4
		exit
	}
' "$idf/partitions.csv")
if [ -z "$ota_offset" ] || [ -z "$app_offset" ]; then
	echo "partitions.csv needs otadata and ota_0 offsets" >&2
	exit 1
fi

flash_mode=$(sed -n 's/.*"flash_mode"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$flasher_args" | head -n 1)
flash_size=$(sed -n 's/.*"flash_size"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$flasher_args" | head -n 1)
flash_freq=$(sed -n 's/.*"flash_freq"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$flasher_args" | head -n 1)
if [ -z "$flash_mode" ] || [ -z "$flash_size" ] || [ -z "$flash_freq" ]; then
	echo "could not read flash settings from $flasher_args" >&2
	exit 1
fi

if [ -z "$output" ]; then
	output="$build_dir/$hardware-idf-v$version-factory.bin"
else
	case "$output" in
	/*) ;;
	*) output="$(pwd -P)/$output" ;;
	esac
fi
mkdir -p "$(dirname "$output")"

(
	cd "$idf"
	pio pkg exec -p tool-esptoolpy -- esptool.py --chip esp32s3 merge_bin \
		--output "$output" \
		--flash_mode "$flash_mode" \
		--flash_freq "$flash_freq" \
		--flash_size "$flash_size" \
		0x0 "$bootloader" \
		0x8000 "$partitions" \
		"$ota_offset" "$ota_data" \
		"$app_offset" "$app"
) >&2

echo "$output"
