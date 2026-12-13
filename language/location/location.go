package location

import (
	"sort"

	"github.com/gql-go/graphql/language/internal/linebreaks"
	"github.com/gql-go/graphql/language/source"
)

type SourceLocation struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

func GetLocation(s *source.Source, position int) SourceLocation {
	if s == nil {
		return SourceLocation{Line: 1, Column: position + 1}
	}
	starts := linebreaks.Of(s)
	// Line terminators that start before position end the lines above it.
	above := sort.SearchInts(starts, position)
	if above == 0 {
		return SourceLocation{Line: 1, Column: position + 1}
	}
	start := starts[above-1]
	end := start + 1
	if s.Body[start] == '\r' && start+1 < len(s.Body) && s.Body[start+1] == '\n' {
		end++
	}
	return SourceLocation{Line: above + 1, Column: position + 1 - end}
}
