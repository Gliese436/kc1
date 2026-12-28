#!/bin/sh
# Rebuilds every model from a directory of sentences, one per line: en.txt, ko.txt...
# The settings are those that did best on sentences kept out of training. A larger
# dictionary, or more classes, was only taken if it saved another 0.3 points.
set -eu
in=$1
cd "$(dirname "$0")/.."
bin=$(mktemp)
trap 'rm -f "$bin"' EXIT
go build -o "$bin" ./cmd/kc1train

train() {
	lang=$1
	shift
	"$bin" -classes 8 "$@" < "$in/$lang.txt" > "models/$lang.txt.new"
	mv "models/$lang.txt.new" "models/$lang.txt"
}
train en    -n 8192 -runes 12 -min 15
train ja    -n 8192 -runes 8  -min 15 -raw 4e00:15 -kind kana
train zh    -n 8192 -runes 8  -min 5  -raw 4e00:15
train zh-TW -n 8192 -runes 8  -min 5  -raw 4e00:15
train ko    -n 8192 -runes 12 -min 5  -raw ac00:14
train tl    -n 8192 -runes 18 -min 15
train id    -n 8192 -runes 12 -min 15
train ms    -n 8192 -runes 12 -min 5
train ru    -n 8192 -runes 12 -min 15
train fr    -n 8192 -runes 12 -min 15
train hi    -n 8192 -runes 7  -min 5
train vi    -n 8192 -runes 12 -min 15
train th    -n 4096 -runes 18 -min 5
