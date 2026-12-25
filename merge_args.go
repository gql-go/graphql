package graphql

import (
	"fmt"
	"slices"
	"strings"
)

// MergeArgs returns a new map with the arguments of every group, each
// ArgumentConfig copied, so that changing the result or one of its arguments
// leaves the groups as they are. The copy is shallow: types, default values
// and Metadata stay shared with the groups. Nil and empty groups add nothing;
// with no groups, MergeArgs returns an empty, writable map.
//
// A name given by more than one group is an error, even with the same
// definition or the same ArgumentConfig, since no group takes precedence; so
// is a nil ArgumentConfig. The error names the duplicate arguments and then
// the nil ones, each list sorted, and the result is then nil. NewSchema
// validates the arguments as for any field.
func MergeArgs(groups ...FieldConfigArgument) (FieldConfigArgument, error) {
	merged := FieldConfigArgument{}
	seen := map[string]bool{}
	var duplicates, nils []string
	for _, group := range groups {
		for name, arg := range group {
			// A nil is reported wherever it is, so the error does not depend
			// on the order of the groups.
			if arg == nil {
				nils = append(nils, name)
			}
			if seen[name] {
				duplicates = append(duplicates, name)
				continue
			}
			seen[name] = true
			if arg != nil {
				c := *arg
				merged[name] = &c
			}
		}
	}
	if len(duplicates) == 0 && len(nils) == 0 {
		return merged, nil
	}
	var problems []string
	if len(duplicates) > 0 {
		slices.Sort(duplicates)
		problems = append(problems, "arguments given by more than one group: "+strings.Join(slices.Compact(duplicates), ", "))
	}
	if len(nils) > 0 {
		slices.Sort(nils)
		problems = append(problems, "nil arguments: "+strings.Join(slices.Compact(nils), ", "))
	}
	return nil, fmt.Errorf("graphql: MergeArgs: %s", strings.Join(problems, "; "))
}
