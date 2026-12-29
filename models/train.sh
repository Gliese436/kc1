#!/bin/sh
# Rebuilds every model from a directory of sentences, one per line: en.txt, ko.txt...
# Optional second argument: directory of word-frequency files (OpenSubtitles etc.).
# The settings are tuned for both held-out compression and compact JS model size.
set -eu
in=$1
freq=${2:-}
cd "$(dirname "$0")/.."
bin=$(mktemp)
trap 'rm -f "$bin"' EXIT
go build -o "$bin" ./cmd/kc1train

train() {
	lang=$1
	shift
	if [ -n "$freq" ] && [ -f "$freq/$lang.txt" ]; then
		"$bin" -freq "$freq/$lang.txt" "$@" < "$in/$lang.txt" > "models/$lang.txt.new"
	else
		"$bin" "$@" < "$in/$lang.txt" > "models/$lang.txt.new"
	fi
	mv "models/$lang.txt.new" "models/$lang.txt"
}

train en    -classes 16 -n 12288 -runes 12 -min 10 -freq-weight 8
train ja    -classes 16 -n 12288 -runes 8  -min 10 -raw 4e00:15 -kind kana -freq-weight 8
train zh    -classes 12 -n 8192  -runes 8  -min 5  -raw 4e00:15 -freq-weight 12
train zh-TW -classes 12 -n 8192  -runes 8  -min 5  -raw 4e00:15 -freq-weight 12
train ko    -classes 12 -n 8192  -runes 12 -min 5  -raw ac00:14 -freq-weight 8
train tl    -classes 16 -n 12288 -runes 18 -min 10 -freq-weight 8
train id    -classes 12 -n 8192  -runes 12 -min 15 -freq-weight 8
train ms    -classes 8  -n 8192  -runes 12 -min 5  -freq-weight 8
train ru    -classes 16 -n 12288 -runes 12 -min 10 -raw 0400:7  -freq-weight 8
train fr    -classes 16 -n 12288 -runes 12 -min 10 -freq-weight 8
train hi    -classes 8  -n 8192  -runes 7  -min 5  -raw 0900:7  -freq-weight 8
train vi    -classes 12 -n 8192  -runes 12 -min 15 -raw 1e00:8  -freq-weight 8
train th    -classes 8  -n 4096  -runes 18 -min 5  -raw 0e00:7  -freq-weight 10
train es    -classes 16 -n 12288 -runes 12 -min 10 -freq-weight 8
train de    -classes 16 -n 12288 -runes 14 -min 10 -freq-weight 8
train it    -classes 16 -n 12288 -runes 12 -min 10 -freq-weight 8
train pt    -classes 16 -n 12288 -runes 12 -min 10 -freq-weight 8
train tr    -classes 16 -n 12288 -runes 14 -min 10 -raw 0100:7  -freq-weight 8
train ar    -classes 12 -n 8192  -runes 12 -min 10 -raw 0600:8  -freq-weight 10
train nl    -classes 16 -n 12288 -runes 14 -min 10 -freq-weight 8
train pl    -classes 16 -n 12288 -runes 14 -min 8  -raw 0100:7  -freq-weight 8
train hu    -classes 16 -n 12288 -runes 14 -min 10 -raw 0100:7  -freq-weight 8
train fi    -classes 16 -n 12288 -runes 14 -min 10 -freq-weight 8
train cs    -classes 16 -n 12288 -runes 14 -min 8  -raw 0100:7  -freq-weight 8
train sv    -classes 12 -n 8192  -runes 14 -min 10 -freq-weight 8
train ro    -classes 12 -n 8192  -runes 12 -min 8  -raw 0100:7  -freq-weight 8
train uk    -classes 16 -n 12288 -runes 12 -min 10 -raw 0400:7  -freq-weight 8
train he    -classes 16 -n 12288 -runes 12 -min 8  -raw 0580:7  -freq-weight 8
train el    -classes 16 -n 8192  -runes 12 -min 8  -raw 0380:7  -freq-weight 8
train fa    -classes 16 -n 8192  -runes 12 -min 8  -raw 0600:8  -freq-weight 10
