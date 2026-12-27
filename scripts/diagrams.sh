#!/usr/bin/env bash
# Draws the Cartouche diagrams of docs/diagrams/ as pictures, each light and
# dark, diagram-<name>-light.png and diagram-<name>-dark.png, by default into
# docs/images/. git ignores that folder: no picture is committed. A release draws
# them with those of the web app (screenshots.sh).
# Usage: diagrams.sh
# A file that cartouche lint reports an error for fails the run, and no picture
# is written then.
# Needs Node.js 22.17 or newer, curl, tar and sha256sum. Cartouche and the two
# packages it needs are downloaded into a temporary folder, checked against their
# sums and unpacked there: nothing is installed and no script of them runs.
# PARTITION_SCREENSHOTS_DIR is where the pictures go.
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)

# The version of Cartouche and of its packages, with the SHA-256 of each archive.
cartouche=0.3.0
cartouche_sum=86250815c3fa42b5b1e9d873ca797420f25dd5ec271c30600d6e3f217363ac45
resvg=2.6.2
resvg_sum=ff51acbb5ee0074601b75c3bea9226a18d346752af787f6d2d3adcdd98493d71
yaml=2.9.1
yaml_sum=4ef6c54cf559b8a207b7b518378230805a1c84af239b14960e8c67c7d59de5d3

fail() {
	echo "diagrams: $*" >&2
	exit 1
}
for name in node curl tar sha256sum; do
	command -v "$name" >/dev/null || fail "$name is needed"
done

shopt -s nullglob
files=("$repo"/docs/diagrams/*.uml.yaml)
[[ ${#files[@]} -gt 0 ]] || fail "no file in docs/diagrams/"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# package <name> <address> <sum> unpacks a checked archive as a module of Node.js.
package() {
	local archive=$work/archive.tgz into=$work/node_modules/$1
	curl --fail --silent --show-error --location --retry 3 --output "$archive" "$2" || fail "could not download $2"
	echo "$3  $archive" | sha256sum --check --status - || fail "$2 does not have the SHA-256 $3"
	mkdir -p "$into"
	tar -xzf "$archive" -C "$into" --strip-components=1
}
package @gravionlabs/cartouche \
	"https://github.com/GravionLabs/cartouche/releases/download/v$cartouche/gravionlabs-cartouche-$cartouche.tgz" "$cartouche_sum"
package @resvg/resvg-wasm "https://registry.npmjs.org/@resvg/resvg-wasm/-/resvg-wasm-$resvg.tgz" "$resvg_sum"
package yaml "https://registry.npmjs.org/yaml/-/yaml-$yaml.tgz" "$yaml_sum"

run() {
	node "$work/node_modules/@gravionlabs/cartouche/dist/cli.js" "$@"
}
run lint "${files[@]}" >&2
mkdir "$work/pictures"
for theme in light dark; do
	run export "${files[@]}" --to png --theme "$theme" --out-dir "$work/pictures" --name 'diagram-{name}-{theme}' >&2
done

out=${PARTITION_SCREENSHOTS_DIR:-$repo/docs/images}
mkdir -p "$out"
cp "$work"/pictures/*.png "$out"/
echo "diagrams: the pictures are in $out" >&2
