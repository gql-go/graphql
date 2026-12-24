package graphql

import (
	"fmt"
	"reflect"
)

// Page is one page of the records of a model, the value that a page object
// type of PageOf resolves. Items are the records of the page; a nil Items is
// an empty page. HasNextPage reports whether more records match after this
// page. TotalCount counts the records that match before pagination, or is
// nil when it is not known.
type Page[T any] struct {
	Items       []T  `json:"items"`
	HasNextPage bool `json:"hasNextPage"`
	TotalCount  *int `json:"totalCount"`
}

// PageOfConfig configures the page object type derived by PageOf. Name is
// the name of the type; the default is the name of the item type followed
// by Page.
type PageOfConfig struct {
	Name string
}

// PageOf returns the page object type of the struct type T, or of the struct
// T points to, derived through reg, with the fields items: [I!]!,
// hasNextPage: Boolean! and totalCount: Int, where I is the object type that
// ObjectOf derives for T. Its fields resolve a Page[T], or any value the
// default resolver reads those fields from, such as a map. reg returns the
// same type for T on every call. A type that cannot be derived is invalid:
// Error returns the error, and NewSchema rejects it. That is the case when T
// is not a struct type or a pointer to one, when its object type is invalid, when the name is
// taken by another type of reg, and when config names the page of a T that
// already has a page with another name. A page becomes invalid with its
// object type, as when T is configured afterwards.
func PageOf[T any](reg *TypeRegistry, config PageOfConfig) *Object {
	reg.init()
	t, err := structType[T]()
	if goType := reflect.TypeFor[T](); err == nil && goType.Kind() == reflect.Pointer && goType.Elem().Kind() == reflect.Pointer {
		// The default resolver dereferences one pointer, so the items would
		// not resolve.
		err = fmt.Errorf("graphql: the page of %v has items with more than one pointer", goType)
	}
	if err != nil {
		return invalidObject(reflect.TypeFor[T](), err)
	}
	k := typeKey{t: t, page: true}
	if page, ok := reg.pages[t]; ok {
		if config.Name != "" && config.Name != page.Name() {
			return invalidObject(t, fmt.Errorf("graphql: the page of %v is already named %s, not %s", t, page.Name(), config.Name))
		}
		return page
	}
	item := ObjectOf[T](reg, ObjectOfConfig{})
	if err := item.Error(); err != nil {
		return invalidObject(t, err)
	}
	name := config.Name
	if name == "" {
		name = item.Name() + "Page"
	}
	if name, err = reg.claimName(k, name); err != nil {
		return invalidObject(t, err)
	}
	page := NewObject(ObjectConfig{
		Name: name,
		Fields: Fields{
			"items":       &Field{Type: NewNonNull(NewList(NewNonNull(item)))},
			"hasNextPage": &Field{Type: NewNonNull(Boolean)},
			"totalCount":  &Field{Type: Int},
		},
	})
	reg.pages[t] = page
	reg.names[name] = k
	return page
}
