package graphql

import (
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// PageInfo is the page information of a connection, as the GraphQL Cursor
// Connections Specification defines it. StartCursor and EndCursor are the
// cursors of the first and last edges, nil when there is no edge.
type PageInfo struct {
	HasNextPage     bool    `json:"hasNextPage"`
	HasPreviousPage bool    `json:"hasPreviousPage"`
	StartCursor     *string `json:"startCursor"`
	EndCursor       *string `json:"endCursor"`
}

// Edge is one record of a connection and the cursor that points at it.
type Edge[T any] struct {
	Node   T      `json:"node"`
	Cursor string `json:"cursor"`
}

// Connection is the value that a connection object type of ConnectionOf
// resolves: the edges of one page, its PageInfo, and the number of records
// that match before pagination, or nil when it is not known.
type Connection[T any] struct {
	Edges      []Edge[T] `json:"edges"`
	PageInfo   PageInfo  `json:"pageInfo"`
	TotalCount *int      `json:"totalCount"`
}

// ConnectionArgs holds the pagination arguments of the GraphQL Cursor
// Connections Specification: first and after page forward, last and before
// backward. Embedded in an argument struct, ArgsOf derives them as the
// arguments first, after, last and before.
type ConnectionArgs struct {
	First  *int
	After  *string
	Last   *int
	Before *string
}

// ConnectionOfConfig configures the connection object type derived by
// ConnectionOf. Name is the name of the connection type; the default is the
// name of the item type followed by Connection. The edge type is named after
// it, with Edge in place of a Connection suffix or after the name.
type ConnectionOfConfig struct {
	Name string
}

var pageInfoType = reflect.TypeFor[PageInfo]()

// ConnectionOf returns the connection object type of the struct type T, or
// of the struct T points to, derived through reg as graphql-relay-js derives
// it: a connection with the fields edges: [E], pageInfo: PageInfo! and
// totalCount: Int, and an edge type E with node: I and cursor: String!, where
// I is the object type that ObjectOf derives for T. Every connection of reg
// shares one PageInfo object type, with hasNextPage: Boolean!,
// hasPreviousPage: Boolean!, startCursor: String and endCursor: String. The
// fields resolve a Connection[T], or any value the default resolver reads
// those fields from, such as a map. reg returns the same type for T on every
// call.
//
// A type that cannot be derived is invalid: Error returns the error, and
// NewSchema rejects it. That is the case when T is not a struct type, when
// its object type is invalid, when a name is taken by another type of reg,
// PageInfo included, and when config names the connection of a T that
// already has one with another name. A connection becomes invalid with its
// object type, as when T is configured afterwards.
func ConnectionOf[T any](reg *TypeRegistry, config ConnectionOfConfig) *Object {
	reg.init()
	t, err := structType[T]()
	if err != nil {
		return invalidObject(reflect.TypeFor[T](), err)
	}
	if connection, ok := reg.connections[t]; ok {
		if config.Name != "" && config.Name != connection.Name() {
			return invalidObject(t, fmt.Errorf("graphql: the connection of %v is already named %s, not %s", t, connection.Name(), config.Name))
		}
		return connection
	}
	item := ObjectOf[T](reg, ObjectOfConfig{})
	if err := item.Error(); err != nil {
		return invalidObject(t, err)
	}
	name := config.Name
	if name == "" {
		name = item.Name() + "Connection"
	}
	connectionKey := typeKey{t: t, wrapper: wrapConnection}
	edgeKey := typeKey{t: t, wrapper: wrapEdge}
	if name, err = reg.claimName(connectionKey, name); err != nil {
		return invalidObject(t, err)
	}
	edgeName, err := reg.claimName(edgeKey, strings.TrimSuffix(name, "Connection")+"Edge")
	if err != nil {
		return invalidObject(t, err)
	}
	// The connection's name is recorded only once both are derived, so a
	// connection named PageInfo is refused here.
	if name == "PageInfo" {
		return invalidObject(t, fmt.Errorf("graphql: %v and %v both derive a type named PageInfo", typeKey{t: pageInfoType, wrapper: wrapPageInfo}, connectionKey))
	}
	// Claimed last, so that a connection refused for its own names leaves
	// the name PageInfo free.
	pageInfo, err := reg.connectionPageInfo()
	if err != nil {
		return invalidObject(t, err)
	}
	edge := NewObject(ObjectConfig{
		Name: edgeName,
		Fields: Fields{
			"node":   &Field{Type: item, cacheTransparent: true},
			"cursor": &Field{Type: NewNonNull(String), cacheTransparent: true},
		},
	})
	connection := NewObject(ObjectConfig{
		Name: name,
		Fields: Fields{
			"edges":      &Field{Type: NewList(edge), cacheTransparent: true},
			"pageInfo":   &Field{Type: NewNonNull(pageInfo), cacheTransparent: true},
			"totalCount": &Field{Type: Int, cacheTransparent: true},
		},
	})
	reg.connections[t] = connection
	reg.edges[t] = edge
	reg.names[name] = connectionKey
	reg.names[edgeName] = edgeKey
	return connection
}

// connectionPageInfo returns the PageInfo object type of reg, deriving it
// the first time.
func (reg *TypeRegistry) connectionPageInfo() (*Object, error) {
	if reg.pageInfo != nil {
		return reg.pageInfo, nil
	}
	k := typeKey{t: pageInfoType, wrapper: wrapPageInfo}
	name, err := reg.claimName(k, "PageInfo")
	if err != nil {
		return nil, err
	}
	reg.pageInfo = NewObject(ObjectConfig{
		Name: name,
		Fields: Fields{
			"hasNextPage":     &Field{Type: NewNonNull(Boolean), cacheTransparent: true},
			"hasPreviousPage": &Field{Type: NewNonNull(Boolean), cacheTransparent: true},
			"startCursor":     &Field{Type: String, cacheTransparent: true},
			"endCursor":       &Field{Type: String, cacheTransparent: true},
		},
	})
	reg.names[name] = k
	return reg.pageInfo, nil
}

const offsetCursorPrefix = "arrayconnection:"

// OffsetCursor returns the cursor of the record at offset, in the format of
// graphql-relay-js: base64 of arrayconnection: followed by the offset.
func OffsetCursor(offset int) string {
	return base64.StdEncoding.EncodeToString([]byte(offsetCursorPrefix + strconv.Itoa(offset)))
}

// CursorOffset returns the offset of a cursor that OffsetCursor, or
// graphql-relay-js, produced, and an error for any other cursor.
func CursorOffset(cursor string) (int, error) {
	decoded, err := base64.StdEncoding.DecodeString(cursor)
	if err == nil {
		if digits, ok := strings.CutPrefix(string(decoded), offsetCursorPrefix); ok {
			if offset, err := strconv.Atoi(digits); err == nil {
				return offset, nil
			}
		}
	}
	return 0, fmt.Errorf("graphql: invalid cursor %q", cursor)
}

// ConnectionFromSlice returns the page of items that args select, as
// connectionFromArray of graphql-relay-js does: after and before bound the
// records by their offset cursors, first keeps the first records of what
// remains and last the last ones, and PageInfo tells whether first or last
// left records out. Its TotalCount is nil. It returns an error for a
// negative first or last and for a cursor that CursorOffset rejects.
func ConnectionFromSlice[T any](items []T, args ConnectionArgs) (Connection[T], error) {
	length := len(items)
	start, end := 0, length
	after, before := -1, end
	var err error
	if args.After != nil {
		if after, err = CursorOffset(*args.After); err != nil {
			return Connection[T]{}, err
		}
		if after >= 0 && after < length {
			start = max(start, after+1)
		}
	}
	if args.Before != nil {
		if before, err = CursorOffset(*args.Before); err != nil {
			return Connection[T]{}, err
		}
		if before >= 0 && before < length {
			end = min(end, before)
		}
	}
	if args.First != nil {
		if *args.First < 0 {
			return Connection[T]{}, errors.New(`graphql: argument "first" must be a non-negative integer`)
		}
		// end-start, not start+first, which may overflow.
		if *args.First < end-start {
			end = start + *args.First
		}
	}
	if args.Last != nil {
		if *args.Last < 0 {
			return Connection[T]{}, errors.New(`graphql: argument "last" must be a non-negative integer`)
		}
		start = max(start, end-*args.Last)
	}
	edges := []Edge[T]{}
	for offset := start; offset < end; offset++ {
		edges = append(edges, Edge[T]{Node: items[offset], Cursor: OffsetCursor(offset)})
	}
	connection := Connection[T]{Edges: edges}
	if len(edges) > 0 {
		first, last := edges[0].Cursor, edges[len(edges)-1].Cursor
		connection.PageInfo.StartCursor, connection.PageInfo.EndCursor = &first, &last
	}
	upper := length
	if args.Before != nil {
		upper = before
	}
	// start > after+1, without after+1, which may overflow; after is -1
	// without a cursor.
	connection.PageInfo.HasPreviousPage = args.Last != nil && start-1 > after
	connection.PageInfo.HasNextPage = args.First != nil && end < upper
	return connection, nil
}
