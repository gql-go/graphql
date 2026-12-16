#!/usr/bin/env bash
# Checks the test layout of the root package described in AGENTS.md: the tests
# of X.go live in X_test.go (package graphql_test) or X_internal_test.go
# (package graphql), and Example functions live in example_test.go or in a
# whole-file example, example_<name>_test.go.
#
# Go declarations are read by the helper in .github/scripts/testlayout, which
# parses the files as the go tool does.
#
# Usage: .github/scripts/testlayout.sh
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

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
	if [[ -n $reason ]]; then
		echo "::error file=$file::$file does not follow the test layout in AGENTS.md ($reason)."
		failed=1
	fi
done

exit "$failed"
