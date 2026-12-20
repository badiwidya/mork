#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

tag=$1
(
    cd dist
    archives=(*.tar.gz)
    if [[ ${#archives[@]} != 2 ]]; then
        echo "Expected exactly two Linux archives" >&2
        exit 1
    fi
    sha256sum -- "${archives[@]}" | diff -u <(sort -k2 checksums.txt) -
)
for arch in amd64 arm64; do
    package="mork_${tag#v}_linux_$arch"
    archive="$package.tar.gz"
    tar -tzf "dist/$archive" | sort | \
        diff -u <(printf '%s\n' "$package"/{LICENSE,README.md,THIRD_PARTY_NOTICES,mork}) -
    tar -xzf "dist/$archive" -C dist
    dir="dist/$package"
    cmp LICENSE "$dir/LICENSE"
    cmp README.md "$dir/README.md"
    cmp bin/THIRD_PARTY_NOTICES "$dir/THIRD_PARTY_NOTICES"

    binary="$dir/mork"
    machine=X86-64
    if [[ $arch == arm64 ]]; then machine=AArch64; fi
    readelf -h "$binary" | grep -E "Machine:.*$machine"
    headers=$(readelf -l -d "$binary")
    if grep -Eq 'INTERP|NEEDED' <<< "$headers"; then
        echo "$archive requires a dynamic loader or shared libraries" >&2
        exit 1
    fi

    if [[ $(go env GOHOSTOS)/$(go env GOHOSTARCH) == linux/$arch ]]; then
        "$binary" --version | grep -Fx "mork $tag"
        "$binary" --help >/dev/null
        echo "$archive verified and executed"
    else
        echo "$archive verified without execution"
    fi
done
