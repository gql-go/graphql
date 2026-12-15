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
# Usage: .github/scripts/testlayout.sh [base]
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
allow=.github/testlayout-allow.txt
base=${1:-}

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
# the Go source on stdin, newline-delimited with a newline on both ends.
test_names() {
	local line name prefix
	names=$'\n'
	while IFS= read -r line || [[ -n $line ]]; do
		[[ $line == 'func '[TBEF]* ]] || continue
		name=${line#func }
		name=${name%%(*}
		for prefix in Test Benchmark Example Fuzz; do
			# As go test: the prefix alone, or followed by a non-lowercase rune.
			if [[ $name == "$prefix" || ($name == "$prefix"* && ${name:${#prefix}:1} != [[:lower:]]) ]]; then
				names+=$name$'\n'
				break
			fi
		done
	done
}

# Sets reason to why the file is not a whole-file example, or to nothing: as
# go/doc defines it, exactly one Example, no other test function, and a
# declaration of its own, so that pkg.go.dev shows the whole file.
whole_file_example() {
	local file=$1 line name ticks tests count=0 others=0 decls=0 raw=0
	test_names <"$file"
	tests=$names
	while IFS= read -r name; do
		[[ -z $name ]] && continue
		if [[ $name == Example* ]]; then
			count=$((count + 1))
		else
			others=$((others + 1))
		fi
	done <<<"$tests"
	# Top-level declarations other than the example and methods, which go/doc
	# does not count, skipping lines that start inside a raw string literal.
	while IFS= read -r line || [[ -n $line ]]; do
		if ((raw == 0)); then
			case $line in
			'func ('*) ;;
			'func '*)
				name=${line#func }
				name=${name%%(*}
				[[ $tests == *$'\n'"$name"$'\n'* ]] || decls=$((decls + 1))
				;;
			'type '* | 'var '* | 'const '*) decls=$((decls + 1)) ;;
			esac
		fi
		ticks=${line//[^\`]/}
		((${#ticks} % 2 == 0)) || raw=$((1 - raw))
	done <"$file"
	if ((count != 1 || others != 0 || decls == 0)); then
		reason="not a whole-file example (one Example, no test functions, declarations of its own); move its examples to example_test.go"
	fi
}

# Sets reason to why a root test file breaks the layout, or to nothing. Plain
# bash, since a process per file makes the check slow on Windows.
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
		whole_file_example "$file"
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
examples=$'\n'$(grep -l '^func Example' -- *_test.go || true)$'\n'

# Untracked files count too, so that a local run sees a new test before it is
# staged.
while IFS= read -r file; do
	[[ $file == */* || ! -f $file ]] && continue
	violation "$file"
	if [[ -n $reason && $listed != *$'\n'"$file"$'\n'* ]]; then
		fail "$file" "$file does not follow the test layout in AGENTS.md ($reason)."
	fi
done < <(git ls-files --cached --others --exclude-standard -- '*_test.go')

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
			test_names < <(git show "$since:$file" 2>/dev/null || true)
			before=$names
			test_names <"$file"
			while IFS= read -r name; do
				[[ -z $name || $before == *$'\n'"$name"$'\n'* ]] && continue
				fail "$file" "$file is listed in $allow and gains $name; put it where the layout names."
			done <<<"$names"
		done < <(git diff --name-only --no-color --no-ext-diff "$since" -- '*_test.go')
	fi
fi

exit "$failed"
