package unifi

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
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
	return nil, fmt.Errorf("multiple %s named %q: %s. Use the ID where one is accepted, or rename the others",
		plural, name, strings.Join(ids, ", "))
}

// lookupNamed is onlyNamed for a data source. It reports the failure and returns
// nil when the name is not that of one object.
func lookupNamed[S any](
	diags *diag.Diagnostics, all []S, subject, name string, nameOf func(*S) *string, id func(*S) string,
) *S {
	found, err := onlyNamed(all, subject, "objects", name, nameOf, id)
	var missing *ui.NotFoundError
	switch {
	case errors.As(err, &missing):
		diags.AddError(subject+" Not Found", fmt.Sprintf("%s with name %s not found", subject, name))
	case err != nil:
		diags.AddError("Ambiguous "+subject, resourcekit.DiagErrorText(err))
	}
	return found
}
