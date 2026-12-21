#!/bin/sh
# Builds one merged factory image for an own-family ESP-IDF board: bootloader,
# partition table, OTA data and app in one file for USB or browser flashing.
#
#   scripts/build-idf-factory.sh [--no-build] [-o <file>] [env]
#
# env defaults to sticky. The script reads the version from firmware/idf/VERSION,
# the target MCU and partition file from the selected PlatformIO environment and
# the partition offsets from that file. Without --no-build it runs PlatformIO
# first. The default output is
# firmware/idf/.pio/build/<env>/<hardware>-idf-v<version>-factory.bin.
set -eu

usage() {
	cat <<'EOF'
usage: scripts/build-idf-factory.sh [--no-build] [-o <file>] [env]

Builds a merged ESP32 or ESP32-S3 factory image for an own-firmware
environment. The image carries the bootloader at 0x0 (ESP32-S3) or 0x1000
(ESP32), the partition table at 0x8000, the OTA data at its partition offset
and the app at the ota_0 offset.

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

# Reads a PlatformIO option for the selected environment; the [env:<name>]
# section overrides [env].
ini_value() {
	awk -v key="$1" -v env="$target_env" '
		/^\[/ {
			section = $0
			gsub(/^\[|\]$/, "", section)
			in_global = (section == "env")
			in_target = (section == "env:" env)
			next
		}
		in_global || in_target {
			line = $0
			sub(/;.*/, "", line)
			pos = index(line, "=")
			if (pos == 0) next
			k = substr(line, 1, pos - 1)
			gsub(/^[ \t]+|[ \t]+$/, "", k)
			if (k != key) next
			v = substr(line, pos + 1)
			gsub(/^[ \t]+|[ \t]+$/, "", v)
			val = v
		}
		END { if (val != "") print val }
	' "$idf/platformio.ini"
}

mcu=$(ini_value board_build.mcu)
case "$mcu" in
esp32s3)
	chip=esp32s3
	bootloader_offset=0x0
	;;
esp32)
	chip=esp32
	bootloader_offset=0x1000
	;;
*)
	echo "unsupported MCU '$mcu' for factory merge; expected esp32 or esp32s3" >&2
	exit 1
	;;
esac
partitions_file=$(ini_value board_build.partitions)
if [ -z "$partitions_file" ]; then
	partitions_file=partitions.csv
fi
partitions_csv="$idf/$partitions_file"
if [ ! -f "$partitions_csv" ]; then
	echo "partition file not found: $partitions_csv" >&2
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
' "$partitions_csv")
app_offset=$(awk -F, '
	$1 ~ /^[[:space:]]*ota_0[[:space:]]*$/ {
		gsub(/[[:space:]]/, "", $4)
		print $4
		exit
	}
' "$partitions_csv")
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
	pio pkg exec -p tool-esptoolpy -- esptool.py --chip "$chip" merge_bin \
		--output "$output" \
		--flash_mode "$flash_mode" \
		--flash_freq "$flash_freq" \
		--flash_size "$flash_size" \
		"$bootloader_offset" "$bootloader" \
		0x8000 "$partitions" \
		"$ota_offset" "$ota_data" \
		"$app_offset" "$app"
) >&2

echo "$output"
