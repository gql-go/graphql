package parser_test

import (
	"errors"
	"testing"

	"github.com/gql-go/graphql/gqlerrors"
	"github.com/gql-go/graphql/language/parser"
)

func TestParseLimitSentinels(t *testing.T) {
	sentinels := []error{parser.ErrMaxTokens, parser.ErrMaxDepth}
	for _, test := range []struct {
		name  string
		parse func() error
		want  error
	}{
		{"MaxTokens", func() error {
			_, err := parser.Parse(parser.ParseParams{Source: "{ foo bar }", Options: parser.ParseOptions{MaxTokens: 3}})
			return err
		}, parser.ErrMaxTokens},
		{"MaxDepth", func() error {
			_, err := parser.Parse(parser.ParseParams{Source: "{ a { b } }", Options: parser.ParseOptions{MaxDepth: 1}})
			return err
		}, parser.ErrMaxDepth},
		{"DefaultMaxDepth", func() error {
			_, err := parser.ParseValue(parser.ParseParams{Source: deepList(parser.DefaultMaxDepth + 1)})
			return err
		}, parser.ErrMaxDepth},
		{"syntax error", func() error {
			_, err := parser.Parse(parser.ParseParams{Source: "{ foo", Options: parser.ParseOptions{MaxTokens: 10, MaxDepth: 10}})
			return err
		}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.parse()
			if err == nil {
				t.Fatal("no error")
			}
			if got := errors.Is(err, gqlerrors.ErrLimit); got != (test.want != nil) {
				t.Errorf("errors.Is(%q, ErrLimit) = %v", err, got)
			}
			for _, sentinel := range sentinels {
				if got := errors.Is(err, sentinel); got != (sentinel == test.want) {
					t.Errorf("errors.Is(%q, %v) = %v", err, sentinel, got)
				}
			}
			if _, ok := err.(*gqlerrors.Error); !ok {
				t.Errorf("got %T, want *gqlerrors.Error", err)
			}
		})
	}
}

func deepList(depth int) string {
	b := make([]byte, 0, 2*depth)
	for i := 0; i < depth; i++ {
		b = append(b, '[')
	}
	for i := 0; i < depth; i++ {
		b = append(b, ']')
	}
	return string(b)
}
