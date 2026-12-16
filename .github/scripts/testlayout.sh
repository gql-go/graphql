#!/usr/bin/env bash
# Checks the test layout described in AGENTS.md: the tests of X.go live in
# X_test.go (package graphql) or in tests/unit/X_test.go (package unit_test),
# and Example functions live in the root, in example_test.go or in a
# whole-file example, example_<name>_test.go.
#
# TODO(#392): stop accepting a root X_test.go in package graphql_test and
# X_internal_test.go once the moves are done.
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
	race_off_test.go
	race_on_test.go
)

# Files in tests/unit that are not named after a root source file.
unit_permanent=(
	doc_test.go
	race_disabled_test.go
	race_enabled_test.go
)

failed=0

# Sets pkg to the package name declared in the Go file.
package_of() {
	local word name rest
	pkg=
	while read -r word name rest; do
		if [[ $word == package ]]; then
			pkg=${name%$'\r'}
			break
		fi
	done <"$1"
}

# Sets reason to why a root test file breaks the layout, or to nothing.
violation() {
	local file=$1 stem name
	reason=
	for name in "${permanent[@]}"; do
		[[ $file == "$name" ]] && return
	done
	package_of "$file"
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
	# A test of X_internal.go is X_internal_test.go too.
	if [[ $stem == *_internal && ! -f $stem.go ]]; then
		[[ -f ${stem%_internal}.go ]] || reason="no source file ${stem%_internal}.go"
		[[ -n $reason || $pkg == graphql ]] || reason="package $pkg, want graphql"
	else
		[[ -f $stem.go ]] || reason="no source file $stem.go"
		[[ -n $reason || $pkg == graphql || $pkg == graphql_test ]] ||
			reason="package $pkg, want graphql"
	fi
	if [[ -z $reason && $examples == *$'\n'"$file"$'\n'* ]]; then
		reason="Example functions belong in example_test.go or a whole-file example"
	fi
}

# Sets reason to why a test file in tests/unit breaks the layout, or to
# nothing.
unit_violation() {
	local file=$1 base=${1#tests/unit/} name named=
	reason=
	if [[ $base == */* ]]; then
		reason="not directly in tests/unit"
		return
	fi
	for name in "${unit_permanent[@]}"; do
		[[ $base == "$name" ]] && named=1
	done
	if [[ -z $named && ! -f ${base%_test.go}.go ]]; then
		reason="no root source file ${base%_test.go}.go"
		return
	fi
	package_of "$file"
	[[ $pkg == unit_test ]] || reason="package $pkg, want unit_test"
	if [[ -z $reason && $examples == *$'\n'"$file"$'\n'* ]]; then
		reason="Example functions belong in the root, in example_test.go or a whole-file example"
	fi
}

# Untracked files count too, so that a local run sees a new test before it is
# staged. tests/unit may not exist yet.
files=()
unit=()
while IFS= read -r file; do
	[[ -f $file ]] || continue
	if [[ $file == tests/unit/* ]]; then
		unit+=("$file")
	elif [[ $file != */* ]]; then
		files+=("$file")
	fi
done < <(git ls-files --cached --others --exclude-standard -- '*_test.go')

# Files that declare an Example function, from one helper run over all files.
# The output is captured first so that a parse error stops the check.
out=$("$helper" names "${files[@]}" ${unit[@]+"${unit[@]}"})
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

for file in ${unit[@]+"${unit[@]}"}; do
	unit_violation "$file"
	if [[ -n $reason ]]; then
		echo "::error file=$file::$file does not follow the test layout in AGENTS.md ($reason)."
		failed=1
	fi
done

# A non-test Go file would make a directory under tests an importable package.
while IFS= read -r file; do
	[[ -f $file && $file != *_test.go ]] || continue
	echo "::error file=$file::$file is not a _test.go file; the directories under tests hold only tests (AGENTS.md)."
	failed=1
done < <(git ls-files --cached --others --exclude-standard -- 'tests/*.go')

exit "$failed"
