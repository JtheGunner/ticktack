#!/bin/sh
# Completes ticktack.app around a built executable and signs it. GoReleaser
# runs it after every build, from the repository root.
#
#   bundle-app.sh <executable> <version> <arch> <is-snapshot>
#
# <executable> ends in ticktack.app/Contents/MacOS/ticktack. CODESIGN_IDENTITY
# names the signing certificate. Only a snapshot may be built without it, and
# is then signed ad hoc.
set -eu

# Leaf certificate of "ticktack Local Signing". macOS ties the permissions of
# users to it, so a release signed with anything else must not be published.
EXPECTED_CERTIFICATE_HASH=285f45da4b86103d2cca110f829ad8f2d2213b9f

executable=$1
version=$2
arch=$3
snapshot=$4

bundle=${executable%/Contents/MacOS/*}
identity=${CODESIGN_IDENTITY:-}

if [ -z "$identity" ]; then
	if [ "$snapshot" != true ]; then
		echo "bundle-app: CODESIGN_IDENTITY is not set; a release must be signed" >&2
		exit 1
	fi
	identity=-
fi

sed "s/__VERSION__/$version/g" "$(dirname "$0")/../packaging/Info.plist" >"$bundle/Contents/Info.plist"
codesign --force --sign "$identity" "$bundle"

if [ "$snapshot" != true ] &&
	! codesign --verify -R="certificate leaf = H\"$EXPECTED_CERTIFICATE_HASH\"" "$bundle" 2>/dev/null; then
	echo "bundle-app: $bundle is not signed with the release certificate" >&2
	exit 1
fi

# The archive takes the two files besides the executable from here.
mkdir -p "dist/bundle_$arch"
cp "$bundle/Contents/Info.plist" "$bundle/Contents/_CodeSignature/CodeResources" "dist/bundle_$arch/"
