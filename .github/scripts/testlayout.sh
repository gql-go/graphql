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

# Files the layout names besides X_test.go and X_internal_test.go: every
# Example function, and the files that exist only for their build tags.
permanent=(
	example_test.go
	race_disabled_test.go
	race_enabled_test.go
	race_off_internal_test.go
	race_on_internal_test.go
)

# Sets reason to why a root test file breaks the layout, or to nothing. Plain
# bash, since a process per file makes the check slow on Windows.
violation() {
	local file=$1 base pkg= want word name rest
	reason=
	for name in "${permanent[@]}"; do
		[[ $file == "$name" ]] && return
	done
	while read -r word name rest; do
		if [[ $word == package ]]; then
			pkg=${name%$'\r'}
			break
		fi
	done <"$file"
	base=${file%_test.go}
	if [[ $base == *_internal ]]; then
		base=${base%_internal}
		want=graphql
	else
		want=graphql_test
	fi
	if [[ ! -f $base.go ]]; then
		reason="no source file $base.go"
	elif [[ $pkg != "$want" ]]; then
		reason="package $pkg, want $want"
	fi
}

# Newline-delimited, with a newline on both ends, since macOS ships bash 3.2,
# which has no associative arrays.
listed=$'\n'
while IFS= read -r line || [[ -n $line ]]; do
	line=${line%$'\r'}
	[[ -z $line || $line == \#* ]] || listed+=$line$'\n'
done <"$allow"

failed=0

# Untracked files count too, so that a local run sees a new test before it is
# staged.
while IFS= read -r file; do
	[[ $file == */* || ! -f $file ]] && continue
	violation "$file"
	if [[ -n $reason && $listed != *$'\n'"$file"$'\n'* ]]; then
		echo "::error file=$file::$file does not follow the test layout in AGENTS.md ($reason)."
		failed=1
	fi
done < <(git ls-files --cached --others --exclude-standard -- '*_test.go')

while IFS= read -r file; do
	[[ -n $file ]] || continue
	if [[ ! -f $file ]]; then
		echo "::error file=$allow::$allow lists $file, which does not exist; remove the line."
		failed=1
		continue
	fi
	violation "$file"
	if [[ -z $reason ]]; then
		echo "::error file=$allow::$allow lists $file, which follows the layout; remove the line."
		failed=1
	fi
done <<<"$listed"

exit "$failed"
