// Package visitshare lets validation ask the visitor to share its stack of
// ancestors with the visit functions instead of copying it for each call,
// which the visitor's exported options cannot express on this release line.
package visitshare

import "sync"

var shared sync.Map // visitor options to struct{}

// Share makes the visits with opts share the stack of ancestors, until
// Unshare. A visit function then gets a view of the stack, valid only during
// the call.
func Share(opts interface{}) {
	shared.Store(opts, struct{}{})
}

// Unshare undoes Share.
func Unshare(opts interface{}) {
	shared.Delete(opts)
}

// Shared reports whether visits with opts share the stack of ancestors.
func Shared(opts interface{}) bool {
	_, ok := shared.Load(opts)
	return ok
}
