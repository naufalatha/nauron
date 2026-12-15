#!/usr/bin/env bash
# Prepares a release of every nauron module at version V: points each adapter at core V,
# runs the checks, then prints the git commands to run. It commits, tags and pushes nothing.
#
#   scripts/release.sh v0.6.0
set -euo pipefail

V=${1:-}
if [[ ! $V =~ ^v[01]\.[0-9]+\.[0-9]+$ ]]; then # v2+ needs a /v2 module path
	echo "usage: $0 v0.X.Y or v1.X.Y" >&2
	exit 1
fi
cd "$(git rev-parse --show-toplevel)"
if [[ -n $(git status --porcelain) ]]; then
	echo "working tree is not clean" >&2
	exit 1
fi

mods=$(find . -mindepth 2 -name go.mod -not -path './.git/*' -exec dirname {} \; | sed 's#^\./##' | sort)
for m in $mods; do
	# only adapters that use core; the replace line keeps local builds on this commit's core
	if grep -q 'github.com/naufalatha/nauron v' "$m/go.mod"; then
		(cd "$m" && go mod edit -require="github.com/naufalatha/nauron@$V")
	fi
done
make tidy check

echo
echo "All modules pass. Now run:"
echo "  git commit -am \"chore: release $V\""
echo "  git tag $V"
for m in $mods; do echo "  git tag $m/$V"; done
echo "  git push origin main --tags"
