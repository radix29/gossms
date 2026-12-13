#!/usr/bin/env bash
# Generate a fresh GOSSMS icon tree without modifying the checked-in assets.
#
# The script deliberately requires a new --output-dir.  It reads the existing
# 512px shipping icon only as an immutable master and writes a complete,
# package-ready hierarchy below the supplied directory:
#   <output>/win/gossms.ico and gossms-256.png
#   <output>/mac/gossms.iconset/
#   <output>/linux/hicolor/<size>x<size>/apps/gossms.png
#
# Usage:
#   docs/ico/generate_icons.sh --output-dir /tmp/gossms-icons

set -euo pipefail

readonly script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
readonly source_master="${script_dir}/linux/hicolor/512x512/apps/gossms.png"
readonly marker_text='Written by ico/generate_icons.sh. This directory is generated outside the checked-in icon tree.'

usage() {
  echo "usage: $(basename -- "$0") --output-dir <new-directory>" >&2
  exit 2
}

[[ $# -eq 2 && $1 == '--output-dir' && -n $2 ]] || usage
readonly output_dir="$2"

if ! command -v magick >/dev/null 2>&1; then
  echo 'error: ImageMagick 7 (`magick`) is required' >&2
  exit 1
fi
if [[ ! -f "$source_master" ]]; then
  echo "error: immutable GOSSMS 512px master not found: ${source_master}" >&2
  exit 1
fi
if [[ -e "$output_dir" ]]; then
  echo "error: output directory already exists; choose a new path to protect existing assets: ${output_dir}" >&2
  exit 1
fi

readonly tmp_dir="$(mktemp -d)"
trap 'rm -rf -- "$tmp_dir"' EXIT

render() {
  local size="$1"
  local destination="$2"
  magick "$source_master" -filter Lanczos -resize "${size}x${size}!" -depth 8 -define png:color-type=6 "$destination"
}

write_marker() {
  local directory="$1"
  mkdir -p -- "$directory"
  printf '%s\n' "$marker_text" > "${directory}/.generated"
}

mkdir -p -- "$output_dir"

win_dir="${output_dir}/win"
write_marker "$win_dir"
render 256 "${win_dir}/gossms-256.png"

ico_frames=()
for size in 16 24 32 48 64 128 256; do
  frame="${tmp_dir}/gossms-${size}.png"
  render "$size" "$frame"
  ico_frames+=("$frame")
done
magick "${ico_frames[@]}" "${win_dir}/gossms.ico"

mac_set="${output_dir}/mac/gossms.iconset"
write_marker "${output_dir}/mac"
mkdir -p -- "$mac_set"
while read -r name size; do
  render "$size" "${mac_set}/${name}"
done <<'MAC_SIZES'
icon_16x16.png 16
icon_16x16@2x.png 32
icon_32x32.png 32
icon_32x32@2x.png 64
icon_128x128.png 128
icon_128x128@2x.png 256
icon_256x256.png 256
icon_256x256@2x.png 512
icon_512x512.png 512
icon_512x512@2x.png 1024
MAC_SIZES

linux_dir="${output_dir}/linux"
write_marker "$linux_dir"
for size in 16 22 24 32 48 64 128 256 512; do
  apps="${linux_dir}/hicolor/${size}x${size}/apps"
  mkdir -p -- "$apps"
  render "$size" "${apps}/gossms.png"
done

echo "wrote a GOSSMS icon tree under ${output_dir}"
