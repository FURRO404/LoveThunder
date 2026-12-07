#!/bin/sh
# Print the version for -ldflags: $VERSION if set, else git describe (the tag, like v1.2.3),
# else "dev". safe.directory: in a Flatpak build the source copy has another owner.
if [ -n "${VERSION:-}" ]; then
	echo "$VERSION"
else
	git -c safe.directory='*' describe --tags --always 2>/dev/null || echo dev
fi
