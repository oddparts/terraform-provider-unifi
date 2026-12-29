package unifi

import (
	ui "oddparts.dev/go-unifi/unifi"
)

// setOrDelete is a member of a nested object that is written whole: one with
// no value leaves the stored object, and one no patch names stays in it.
func setOrDelete[T comparable](v T) ui.Opt[T] {
	var none T
	if v == none {
		return ui.Delete[T]()
	}
	return ui.Set(v)
}

func setOrDeleteSlice[T any](v []T) ui.OptSlice[T] {
	if len(v) == 0 {
		return ui.DeleteSlice[T]()
	}
	return ui.SetSlice(v)
}
