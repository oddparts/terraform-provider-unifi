package unifi

import (
	"maps"
	"reflect"
	"testing"
)

// restCollection is a v1 collection of one site.
func restCollection(site, name string) *wireCollection {
	return &wireCollection{path: "/api/s/" + site + "/rest/" + name, v1: true}
}

// patchedResource is what the checks shared by every v1 resource need to know.
type patchedResource struct {
	typeName   string
	collection string
	// base sets the required attributes only, full every optional one too.
	base, full map[string]any
	// change is one attribute edit of base; wire and stored are its key and
	// the value the controller then holds.
	change map[string]any
	wire   string
	stored any
}

func (w patchedResource) start(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := restCollection("default", w.collection)
	c := newWireController(t, col)
	return col, c, newWireResource(t, c.url, w.typeName)
}

// run checks import, an unmodelled key, drift and a write the controller drops.
func (w patchedResource) run(t *testing.T) {
	t.Helper()
	changed := merged(w.base, w.change)

	for name, config := range map[string]map[string]any{"base": w.base, "full": w.full} {
		t.Run("import then an empty plan, "+name, func(t *testing.T) {
			col, c, r := w.start(t)
			r.apply(t, config)
			imported := newWireResource(t, c.url, w.typeName)
			id, _ := col.docs[0]["_id"].(string)
			imported.importID(t, id)
			imported.requireNoChanges(t, config)
		})
		t.Run("zeros left out of the answers, "+name, func(t *testing.T) {
			w.requireZerosUnreported(t, config)
			col, c, r := w.start(t)
			r.apply(t, config)
			col.answer = omitZeros
			imported := newWireResource(t, c.url, w.typeName)
			id, _ := col.docs[0]["_id"].(string)
			imported.importID(t, id)
			imported.requireNoChanges(t, config)
		})
	}

	t.Run("an unmodelled key survives an update", func(t *testing.T) {
		col, _, r := w.start(t)
		r.apply(t, w.base)
		col.docs[0]["future_key"] = "kept"
		r.apply(t, changed)
		if got := col.docs[0]["future_key"]; got != "kept" {
			t.Errorf("future_key = %v after an update, want it kept", got)
		}
	})

	t.Run("drift is seen", func(t *testing.T) {
		col, _, r := w.start(t)
		r.apply(t, w.base)
		col.docs[0][w.wire] = w.stored
		if changes := r.changes(t, w.base); len(changes) == 0 {
			t.Errorf("%s = %v set on the controller plans nothing", w.wire, w.stored)
		}
	})

	drop := func(t *testing.T) *wireResource {
		t.Helper()
		col, _, r := w.start(t)
		r.apply(t, w.base)
		col.store = func(body map[string]any) { delete(body, w.wire) }
		return r
	}

	t.Run("a dropped write is planned again", func(t *testing.T) {
		r := drop(t)
		r.tryApply(t, r.config(t, changed))
		if changes := r.changes(t, changed); len(changes) == 0 {
			t.Errorf("a dropped %s plans nothing", w.wire)
		}
	})

	t.Run("a dropped write is reported", func(t *testing.T) {
		r := drop(t)
		diags, _ := r.tryApply(t, r.config(t, changed))
		if len(diags) == 0 {
			t.Errorf("a dropped %s was not reported", w.wire)
		}
	})
}

// omitZeros leaves every false, zero and empty value out of an answer.
func omitZeros(doc map[string]any) {
	maps.DeleteFunc(doc, func(_ string, value any) bool {
		switch value := value.(type) {
		case bool:
			return !value
		case float64:
			return value == 0
		case string:
			return value == ""
		case []any:
			return len(value) == 0
		}
		return value == nil
	})
}

// requirePlansNothing applies config and expects an empty plan.
func (w patchedResource) requirePlansNothing(t *testing.T, config map[string]any) {
	t.Helper()
	_, _, r := w.start(t)
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

// requireZerosUnreported applies config, then expects an empty plan from a
// controller that leaves the zeros out of its answers.
func (w patchedResource) requireZerosUnreported(t *testing.T, config map[string]any) {
	t.Helper()
	col, _, r := w.start(t)
	r.apply(t, config)
	col.answer = omitZeros
	r.requireNoChanges(t, config)
}

// requireCleared applies from and then to, which leaves out the one attribute
// stored as wire, and expects the controller to hold its zero value.
func (w patchedResource) requireCleared(t *testing.T, from, to map[string]any, wire string) {
	t.Helper()
	col, _, r := w.start(t)
	r.apply(t, from)
	r.apply(t, to)
	switch got := col.docs[0][wire].(type) {
	case string, float64:
		if !reflect.ValueOf(got).IsZero() {
			t.Errorf("%s = %v after removing it, want its zero value", wire, got)
		}
	case []any:
		if len(got) > 0 {
			t.Errorf("%s = %v after removing it, want []", wire, got)
		}
	default:
		t.Errorf("%s = %v after removing it, want its zero value", wire, got)
	}
	r.requireNoChanges(t, to)
}

// requireRemovalHandled applies from and then to, which leaves attributes out.
// The apply must fail with a reason, or succeed and then plan nothing.
func (w patchedResource) requireRemovalHandled(t *testing.T, from, to map[string]any) {
	t.Helper()
	_, _, r := w.start(t)
	r.apply(t, from)
	diags, inconsistent := r.tryApply(t, r.config(t, to))
	if len(diags) > 0 {
		return
	}
	for _, problem := range inconsistent {
		t.Errorf("inconsistent result after apply: %s", problem)
	}
	r.requireNoChanges(t, to)
}
