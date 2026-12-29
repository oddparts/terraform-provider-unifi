// Package quirks answers what the connected controller does differently.
package quirks

import (
	"strconv"
	"strings"

	"oddparts.dev/go-unifi/meta"
)

// For is meta.QuirksFor, with an answer for a controller nobody measured: a
// newer major behaves as the newest measured one, and an older or unreadable
// version as the oldest.
func For(version string) meta.Quirks {
	if q, err := meta.QuirksFor(version); err == nil {
		return q
	}
	nearest := meta.ReleaseNames[0]
	if newest := meta.ReleaseNames[len(meta.ReleaseNames)-1]; major(version) > major(newest) {
		nearest = newest
	}
	q, _ := meta.QuirksFor(nearest)
	return q
}

func major(version string) int {
	head, _, _ := strings.Cut(version, ".")
	n, _ := strconv.Atoi(head)
	return n
}
