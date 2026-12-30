package unifi

import (
	"fmt"
	"slices"
	"strings"

	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// onlyNamed returns the object called name. The controller lets names repeat, so
// it refuses to pick one of several.
func onlyNamed[S any](all []S, kind, plural, name string, nameOf func(*S) *string, id func(*S) string) (*S, error) {
	var found *S
	var ids []string
	for i := range all {
		if util.OrZero(nameOf(&all[i])) == name {
			found = &all[i]
			ids = append(ids, id(found))
		}
	}
	switch len(ids) {
	case 0:
		return nil, &ui.NotFoundError{Type: kind, Attr: "Name", Value: name}
	case 1:
		return found, nil
	}
	slices.Sort(ids)
	return nil, fmt.Errorf("multiple %s named %q, so import by ID: %s", plural, name, strings.Join(ids, ", "))
}
