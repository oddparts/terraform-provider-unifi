package unifi

import (
	"flag"
	"slices"
	"strings"
	"testing"
)

var runKnown = flag.Bool("wire-known", false, "run the wire traps that are skipped as known")

// wireTrap is a sequence of configurations whose last one must settle: apply
// without an error, keep every planned value and then plan nothing.
type wireTrap struct {
	// known skips the trap, with what the code does wrong today.
	known   string
	configs []map[string]any
}

func runWireTraps(t *testing.T, typeName string, collections func() []*wireCollection, traps map[string]wireTrap) {
	t.Helper()
	for name, trap := range traps {
		t.Run(name, func(t *testing.T) {
			skipKnown(t, trap.known)
			c := newWireController(t, collections()...)
			r := newWireResource(t, c.url, typeName)
			for _, config := range trap.configs {
				diags, problems := r.tryApply(t, r.config(t, config))
				requireNoProtoErrors(t, "ApplyResourceChange", diags)
				if len(problems) > 0 {
					t.Errorf("inconsistent result after apply: %v", problems)
				}
			}
			r.requireNoChanges(t, trap.configs[len(trap.configs)-1])
		})
	}
}

func skipKnown(t *testing.T, known string) {
	t.Helper()
	if known != "" && !*runKnown {
		t.Skip("known: " + known)
	}
}

// wireFixture is one resource and an object of it on a fake controller; the
// first collection is the one that holds the object.
type wireFixture struct {
	typeName    string
	collections func() []*wireCollection
	config      map[string]any
}

func (f wireFixture) apply(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	collections := f.collections()
	c := newWireController(t, collections...)
	r := newWireResource(t, c.url, f.typeName)
	r.apply(t, f.config)
	c.takeWrites()
	return collections[0], c, r
}

// requireImport imports the fixture's object by handle and wants its own
// configuration to plan nothing then.
func (f wireFixture) requireImport(t *testing.T, handle string) {
	t.Helper()
	_, c, _ := f.apply(t)
	r := newWireResource(t, c.url, f.typeName)
	r.importID(t, handle)
	r.requireNoChanges(t, f.config)
}

// requireUnmodelledKeySurvives wants a stored key this provider does not know
// to outlive an update.
func (f wireFixture) requireUnmodelledKeySurvives(t *testing.T, change map[string]any) {
	t.Helper()
	col, c, r := f.apply(t)
	doc := col.docs[len(col.docs)-1]
	doc["future_key"] = "kept"
	r.apply(t, merged(f.config, change))
	if len(c.takeWrites()) == 0 {
		t.Error("the update wrote nothing")
	}
	if got := col.docs[len(col.docs)-1]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

// requireDriftSeen changes the stored object and wants the plan to name
// attribute.
func (f wireFixture) requireDriftSeen(t *testing.T, attribute string, change map[string]any) {
	t.Helper()
	col, _, r := f.apply(t)
	for key, value := range change {
		col.docs[len(col.docs)-1][key] = value
	}
	requireChangeOf(t, r.changes(t, f.config), attribute)
}

// requireRemovalReported leaves attribute out of the configuration and wants
// the apply to name it, since the provider cannot clear it.
func (f wireFixture) requireRemovalReported(t *testing.T, attribute string) {
	t.Helper()
	_, _, r := f.apply(t)
	diags, _ := r.tryApply(t, r.config(t, merged(f.config, map[string]any{attribute: nil})))
	if got := protoErrorText(diags); !slices.ContainsFunc(diags, notStored) || !strings.Contains(got, attribute) {
		t.Errorf("removing %s is not reported: %q", attribute, got)
	}
}

// requireDroppedValueSeen has the controller ignore keys of every write. The
// apply may say so; if not, the next plan must name attribute.
func (f wireFixture) requireDroppedValueSeen(t *testing.T, attribute string, keys ...string) {
	t.Helper()
	collections := f.collections()
	collections[0].store = func(body map[string]any) {
		for _, key := range keys {
			delete(body, key)
		}
	}
	c := newWireController(t, collections...)
	r := newWireResource(t, c.url, f.typeName)
	r.tryApply(t, r.config(t, f.config))
	requireChangeOf(t, r.changes(t, f.config), attribute)
}

// wireBlock is a nested object of a configuration or a stored document.
func wireBlock(holder map[string]any, name string) map[string]any {
	block, _ := holder[name].(map[string]any)
	return block
}

func requireChangeOf(t *testing.T, changes []string, attribute string) {
	t.Helper()
	if !strings.Contains(strings.Join(changes, "\n"), `"`+attribute+`"`) {
		t.Errorf("the plan does not change %s: %v", attribute, changes)
	}
}
