#!/usr/bin/env bash
# Checks the test layout of the root package described in AGENTS.md: the tests
# of X.go live in X_test.go (package graphql_test) or X_internal_test.go
# (package graphql). Files that do not follow it yet are listed in
# .github/testlayout-allow.txt; the check also fails on a listed file that
# follows the layout or no longer exists, so that the list only shrinks.
#
# Usage: .github/scripts/testlayout.sh
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
allow=.github/testlayout-allow.txt

# Prints the reason a root test file breaks the layout, or nothing.
violation() {
	local file=$1 base pkg want
	base=${file%_test.go}
	pkg=$(grep -m1 '^package ' "$file" | awk '{print $2}')
	if [[ $base == *_internal ]]; then
		base=${base%_internal}
		want=graphql
	else
		want=graphql_test
	fi
	if [[ ! -f $base.go ]]; then
		echo "no source file $base.go"
	elif [[ $pkg != "$want" ]]; then
		echo "package $pkg, want $want"
	fi
}

listed=$(grep -v -e '^#' -e '^$' "$allow" | tr -d '\r')
failed=0

while IFS= read -r file; do
	reason=$(violation "$file")
	if [[ -n $reason ]] && ! grep -qxF "$file" <<<"$listed"; then
		echo "::error file=$file::$file does not follow the test layout in AGENTS.md ($reason)."
		failed=1
	fi
done < <(git ls-files -- '*_test.go' | grep -v /)

while IFS= read -r file; do
	if [[ ! -f $file ]]; then
		echo "::error file=$allow::$allow lists $file, which does not exist; remove the line."
		failed=1
	elif [[ -z $(violation "$file") ]]; then
		echo "::error file=$allow::$allow lists $file, which follows the layout; remove the line."
		failed=1
	fi
done <<<"$listed"

exit "$failed"
