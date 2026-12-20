#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

notice() {
    printf '\n--- %s ---\n\n' "$1"
    cat "$2"
    echo
}

mkdir -p bin
exec > bin/THIRD_PARTY_NOTICES
echo "Third-party notices for mork"

goroot=$(go env GOROOT)
license="$goroot/LICENSE"
if [[ ! -s $license ]]; then
    # NixOS omits the root LICENSE. Go vendors the same text with x/sys.
    license="$goroot/src/vendor/golang.org/x/sys/LICENSE"
fi
notice "Go runtime and standard library ($(go env GOVERSION))" "$license"
notice "Additional Go notices" scripts/licenses/Go.txt

# Include only modules used by the Linux builds, including transitive imports.
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go list -deps \
        -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/mork
done | sort -u | while read -r module version dir; do
    for file in LICENSE LICENSE.txt COPYING; do
        if [[ -s $dir/$file ]]; then
            notice "$module $version" "$dir/$file"
            continue 2
        fi
    done
    echo "No license found for $module $version" >&2
    exit 1
done

notice "Unicode data (https://www.unicode.org/license.txt)" scripts/licenses/Unicode.txt
notice "Pygments lexers and styles in Chroma (https://github.com/pygments/pygments)" scripts/licenses/Pygments.txt
notice ".NET regular expressions in regexp2 (https://github.com/microsoft/referencesource)" scripts/licenses/DotNet.txt
notice "ncurses include/Caps data in xo/terminfo (https://ftp.gnu.org/pub/gnu/ncurses/ncurses-6.3.tar.gz)" scripts/licenses/ncurses.txt
notice "tmux colour.c in x/ansi (https://github.com/tmux/tmux)" scripts/licenses/tmux.txt
notice "HSLuv in go-colorful (https://github.com/hsluv/hsluv-go)" scripts/licenses/HSLuv.txt
notice "foot keymap.h in ultraviolet (https://codeberg.org/dnkl/foot)" scripts/licenses/foot.txt
