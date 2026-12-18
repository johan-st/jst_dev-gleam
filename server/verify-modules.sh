#!/bin/sh
set -eu

# Scion declares "module scion". Go verifies the short name instead of
# the replacement's cache entry. Verify the same files by their cache paths
# in a temporary module, leaving the build inputs untouched.
tmp=$(mktemp -d)
trap 'rm -f "$tmp/check.mod" "$tmp/check.sum" && rmdir "$tmp"' EXIT
cp go.mod "$tmp/check.mod"
cp go.sum "$tmp/check.sum"
path=$(go list -m -f '{{.Replace.Path}}' scion)
version=$(go list -m -f '{{.Replace.Version}}' scion)
dir=$(go list -m -f '{{.Replace.Dir}}' scion)
go mod edit -modfile="$tmp/check.mod" -droprequire=scion -dropreplace=scion \
    -require="$path@$version" -replace="$path=$dir"
go mod verify -modfile="$tmp/check.mod"
