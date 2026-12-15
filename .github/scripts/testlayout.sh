#!/usr/bin/env bash
# Checks the test layout of the root package described in AGENTS.md: the tests
# of X.go live in X_test.go (package graphql_test) or X_internal_test.go
# (package graphql), and Example functions live in example_test.go or in a
# whole-file example, example_<name>_test.go. Files that do not follow it yet
# are listed in .github/testlayout-allow.txt; the check also fails on a listed
# file that follows the layout or no longer exists, so that the list only
# shrinks.
#
# Given a base revision, it also fails when the list gains an entry or a
# listed file gains a test function since the merge base, so that new tests
# go where the layout puts them.
#
# Go declarations are read by the helper in .github/scripts/testlayout, which
# parses the files as the go tool does.
#
# Usage: .github/scripts/testlayout.sh [base]
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
allow=.github/testlayout-allow.txt
base=${1:-}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
helper=$tmp/testlayout.exe
GOWORK=off go build -o "$helper" ./.github/scripts/testlayout

# Files the layout names besides X_test.go and X_internal_test.go: every
# Example function, and the files that exist only for their build tags.
permanent=(
	example_test.go
	race_disabled_test.go
	race_enabled_test.go
	race_off_internal_test.go
	race_on_internal_test.go
)

failed=0
fail() {
	echo "::error file=$1::$2"
	failed=1
}

# Sets list to the entries read from stdin, newline-delimited with a newline
# on both ends, since macOS ships bash 3.2, which has no associative arrays.
read_list() {
	local line
	list=$'\n'
	while IFS= read -r line || [[ -n $line ]]; do
		line=${line%$'\r'}
		[[ -z $line || $line == \#* ]] || list+=$line$'\n'
	done
}

# Sets names to the test, benchmark, example and fuzz functions declared in
# the Go file, newline-delimited with a newline on both ends.
test_names() {
	names=$'\n'$("$helper" names "$1" | cut -f2)$'\n'
}

# Sets reason to why a root test file breaks the layout, or to nothing.
violation() {
	local file=$1 stem pkg= word name rest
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
	if [[ $file == example_*_test.go ]]; then
		local rc=0
		"$helper" wholefile "$file" || rc=$?
		# Exit status 2 is a parse error, already printed by the helper.
		((rc != 2)) || exit 2
		((rc == 0)) ||
			reason="not a whole-file example as pkg.go.dev shows one (one Example, no other test function, declarations of its own); move its examples to example_test.go"
		[[ -n $reason || $pkg == graphql_test ]] || reason="package $pkg, want graphql_test"
		return
	fi
	stem=${file%_test.go}
	# An external test of X_internal.go is X_internal_test.go too.
	if [[ $stem == *_internal && ! ($pkg == graphql_test && -f $stem.go) ]]; then
		[[ -f ${stem%_internal}.go ]] || reason="no source file ${stem%_internal}.go"
		[[ -n $reason || $pkg == graphql ]] || reason="package $pkg, want graphql"
	else
		[[ -f $stem.go ]] || reason="no source file $stem.go"
		[[ -n $reason || $pkg == graphql_test ]] || reason="package $pkg, want graphql_test"
	fi
	if [[ -z $reason && $examples == *$'\n'"$file"$'\n'* ]]; then
		reason="Example functions belong in example_test.go or a whole-file example"
	fi
}

read_list <"$allow"
listed=$list

# Untracked files count too, so that a local run sees a new test before it is
# staged.
files=()
while IFS= read -r file; do
	[[ $file == */* || ! -f $file ]] || files+=("$file")
done < <(git ls-files --cached --others --exclude-standard -- '*_test.go')

# Files that declare an Example function, from one helper run over all files.
# The output is captured first so that a parse error stops the check.
out=$("$helper" names "${files[@]}")
examples=$'\n'
while IFS=$'\t' read -r file name; do
	[[ $name == Example* && $examples != *$'\n'"$file"$'\n'* ]] && examples+=$file$'\n'
done <<<"$out"

for file in "${files[@]}"; do
	violation "$file"
	if [[ -n $reason && $listed != *$'\n'"$file"$'\n'* ]]; then
		fail "$file" "$file does not follow the test layout in AGENTS.md ($reason)."
	fi
done

while IFS= read -r file; do
	[[ -n $file ]] || continue
	if [[ ! -f $file ]]; then
		fail "$allow" "$allow lists $file, which does not exist; remove the line."
		continue
	fi
	violation "$file"
	if [[ -z $reason ]]; then
		fail "$allow" "$allow lists $file, which follows the layout; remove the line."
	fi
done <<<"$listed"

if [[ -n $base ]]; then
	since=$(git merge-base "$base" HEAD)
	if old=$(git show "$since:$allow" 2>/dev/null); then
		read_list <<<"$old"
		old=$list
		while IFS= read -r file; do
			[[ -z $file || $old == *$'\n'"$file"$'\n'* ]] && continue
			fail "$allow" "$allow gains $file; put the test where the layout names instead."
		done <<<"$listed"

		# Compares names rather than diff lines, so that reordering or editing a
		# test is not a new one, and against the working tree, so that a local
		# run sees uncommitted work.
		while IFS= read -r file; do
			[[ $listed == *$'\n'"$file"$'\n'* && -f $file ]] || continue
			if git show "$since:$file" >"$tmp/before.go" 2>/dev/null; then
				test_names "$tmp/before.go"
				before=$names
			else
				before=$'\n'
			fi
			test_names "$file"
			while IFS= read -r name; do
				[[ -z $name || $before == *$'\n'"$name"$'\n'* ]] && continue
				fail "$file" "$file is listed in $allow and gains $name; put it where the layout names."
			done <<<"$names"
		done < <(git diff --name-only --no-color --no-ext-diff "$since" -- '*_test.go')
	fi
fi

exit "$failed"
