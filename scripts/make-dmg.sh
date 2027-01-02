#!/bin/bash
set -euo pipefail

app="$1"
output="$2"
test -d "$app/Contents/MacOS"
test ! -e "$output"
codesign --verify --deep --strict "$app"

stage=$(mktemp -d)
trap 'rm -r "$stage"' EXIT
ditto "$app" "$stage/Say It.app"
ln -s /Applications "$stage/Applications"
hdiutil create -quiet -volname "Say It" -srcfolder "$stage" -fs HFS+ -format UDZO "$output"
hdiutil verify -quiet "$output"
