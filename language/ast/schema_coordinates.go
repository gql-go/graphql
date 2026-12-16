package ast

import (
	"github.com/gql-go/graphql/language/kinds"
)

// SchemaCoordinate is a parsed schema coordinate, which names an element of
// a schema: a *TypeCoordinate, *MemberCoordinate, *ArgumentCoordinate,
// *DirectiveCoordinate or *DirectiveArgumentCoordinate.
type SchemaCoordinate interface {
	Node
	isSchemaCoordinate()
}

var _ SchemaCoordinate = (*TypeCoordinate)(nil)
var _ SchemaCoordinate = (*MemberCoordinate)(nil)
var _ SchemaCoordinate = (*ArgumentCoordinate)(nil)
var _ SchemaCoordinate = (*DirectiveCoordinate)(nil)
var _ SchemaCoordinate = (*DirectiveArgumentCoordinate)(nil)

// TypeCoordinate names a type, as in Book.
type TypeCoordinate struct {
	Kind string
	Loc  *Location
	Name *Name
}

// NewTypeCoordinate returns c with its Kind set, or a new TypeCoordinate when
// c is nil.
func NewTypeCoordinate(c *TypeCoordinate) *TypeCoordinate {
	if c == nil {
		c = &TypeCoordinate{}
	}
	c.Kind = kinds.TypeCoordinate
	return c
}

// GetKind returns the node's kind, kinds.TypeCoordinate.
func (c *TypeCoordinate) GetKind() string { return c.Kind }

// GetLoc returns the node's location in the source, or nil.
func (c *TypeCoordinate) GetLoc() *Location { return c.Loc }

func (c *TypeCoordinate) isSchemaCoordinate() {}

// MemberCoordinate names a field, an input field or an enum value of a type,
// as in Book.title.
type MemberCoordinate struct {
	Kind       string
	Loc        *Location
	Name       *Name
	MemberName *Name
}

// NewMemberCoordinate returns c with its Kind set, or a new MemberCoordinate
// when c is nil.
func NewMemberCoordinate(c *MemberCoordinate) *MemberCoordinate {
	if c == nil {
		c = &MemberCoordinate{}
	}
	c.Kind = kinds.MemberCoordinate
	return c
}

// GetKind returns the node's kind, kinds.MemberCoordinate.
func (c *MemberCoordinate) GetKind() string { return c.Kind }

// GetLoc returns the node's location in the source, or nil.
func (c *MemberCoordinate) GetLoc() *Location { return c.Loc }

func (c *MemberCoordinate) isSchemaCoordinate() {}

// ArgumentCoordinate names an argument of a field, as in
// Query.books(author:).
type ArgumentCoordinate struct {
	Kind         string
	Loc          *Location
	Name         *Name
	FieldName    *Name
	ArgumentName *Name
}

// NewArgumentCoordinate returns c with its Kind set, or a new
// ArgumentCoordinate when c is nil.
func NewArgumentCoordinate(c *ArgumentCoordinate) *ArgumentCoordinate {
	if c == nil {
		c = &ArgumentCoordinate{}
	}
	c.Kind = kinds.ArgumentCoordinate
	return c
}

// GetKind returns the node's kind, kinds.ArgumentCoordinate.
func (c *ArgumentCoordinate) GetKind() string { return c.Kind }

// GetLoc returns the node's location in the source, or nil.
func (c *ArgumentCoordinate) GetLoc() *Location { return c.Loc }

func (c *ArgumentCoordinate) isSchemaCoordinate() {}

// DirectiveCoordinate names a directive, as in @deprecated.
type DirectiveCoordinate struct {
	Kind string
	Loc  *Location
	Name *Name
}

// NewDirectiveCoordinate returns c with its Kind set, or a new
// DirectiveCoordinate when c is nil.
func NewDirectiveCoordinate(c *DirectiveCoordinate) *DirectiveCoordinate {
	if c == nil {
		c = &DirectiveCoordinate{}
	}
	c.Kind = kinds.DirectiveCoordinate
	return c
}

// GetKind returns the node's kind, kinds.DirectiveCoordinate.
func (c *DirectiveCoordinate) GetKind() string { return c.Kind }

// GetLoc returns the node's location in the source, or nil.
func (c *DirectiveCoordinate) GetLoc() *Location { return c.Loc }

func (c *DirectiveCoordinate) isSchemaCoordinate() {}

// DirectiveArgumentCoordinate names an argument of a directive, as in
// @deprecated(reason:).
type DirectiveArgumentCoordinate struct {
	Kind         string
	Loc          *Location
	Name         *Name
	ArgumentName *Name
}

// NewDirectiveArgumentCoordinate returns c with its Kind set, or a new
// DirectiveArgumentCoordinate when c is nil.
func NewDirectiveArgumentCoordinate(c *DirectiveArgumentCoordinate) *DirectiveArgumentCoordinate {
	if c == nil {
		c = &DirectiveArgumentCoordinate{}
	}
	c.Kind = kinds.DirectiveArgumentCoordinate
	return c
}

// GetKind returns the node's kind, kinds.DirectiveArgumentCoordinate.
func (c *DirectiveArgumentCoordinate) GetKind() string { return c.Kind }

// GetLoc returns the node's location in the source, or nil.
func (c *DirectiveArgumentCoordinate) GetLoc() *Location { return c.Loc }

func (c *DirectiveArgumentCoordinate) isSchemaCoordinate() {}
