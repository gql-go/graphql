#!/usr/bin/env bash
# Checks the test layout described in AGENTS.md: the tests of X.go live in
# X_test.go (package graphql) or in tests/unit/X_test.go (package unit_test),
# and Example functions live in the root, in example_test.go or in a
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

# Files the layout names besides X_test.go, with their package: every Example
# function, and the files that exist only for their build tags.
permanent=(
	example_test.go:graphql_test
	race_off_test.go:graphql
	race_on_test.go:graphql
)

# Files in tests/unit that are not named after a root source file.
unit_permanent=(
	doc_test.go
	race_disabled_test.go
	race_enabled_test.go
)

failed=0

# Sets pkg to the package name of the Go file, as the helper parsed it.
package_of() {
	local rest
	pkg=
	if [[ $packages == *$'\n'"$1"$'\t'* ]]; then
		rest=${packages#*$'\n'"$1"$'\t'}
		pkg=${rest%%$'\n'*}
	fi
}

# Sets reason to why a root test file breaks the layout, or to nothing.
violation() {
	local file=$1 stem name
	reason=
	package_of "$file"
	for name in "${permanent[@]}"; do
		[[ $file == "${name%%:*}" ]] || continue
		[[ $pkg == "${name#*:}" ]] || reason="package $pkg, want ${name#*:}"
		if [[ -z $reason && $file == example_test.go && $tests == *$'\n'"$file"$'\n'* ]]; then
			reason="only Example functions belong here; tests of the exported API go in tests/unit"
		elif [[ -z $reason && $file != example_test.go && $examples == *$'\n'"$file"$'\n'* ]]; then
			reason="Example functions belong in example_test.go or a whole-file example"
		fi
		return
	done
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
	[[ -f $stem.go ]] || reason="no source file $stem.go"
	[[ -n $reason || $pkg == graphql ]] ||
		reason="package $pkg, want graphql; tests of the exported API go in tests/unit/$file"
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

# The package of each file, the files that declare an Example function, and
# the files that declare any other test function, from one helper run over
# all files. The output is captured first so that a parse error stops the
# check.
out=$("$helper" names "${files[@]}" ${unit[@]+"${unit[@]}"})
packages=$'\n'
examples=$'\n'
tests=$'\n'
while IFS=$'\t' read -r file name; do
	if [[ $name == "package "* ]]; then
		packages+=$file$'\t'${name#package }$'\n'
	elif [[ $name == Example* ]]; then
		[[ $examples == *$'\n'"$file"$'\n'* ]] || examples+=$file$'\n'
	elif [[ -n $name ]]; then
		[[ $tests == *$'\n'"$file"$'\n'* ]] || tests+=$file$'\n'
	fi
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
