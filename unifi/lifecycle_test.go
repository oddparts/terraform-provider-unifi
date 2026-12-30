package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"oddparts.dev/go-unifi/meta"
	"oddparts.dev/terraform-provider-unifi/internal/controllerregex"
	"oddparts.dev/terraform-provider-unifi/internal/metatest"
)

// The lifecycle test walks every registered resource and unifi_setting
// section: create, change each attribute alone, remove it, put it back,
// import and delete, with an empty plan after every step. The cases come from
// the served schema, and what an attribute may change on the controller from
// provider-codegen/policy. lifecycle_examples_test.go holds the values.

// lifecycleObject is one resource or settings section and its example values.
type lifecycleObject struct {
	collections func() []*wireCollection
	// shapes are configurations to start from, the smallest first. The last
	// one that sets an attribute is where that attribute is changed.
	shapes []map[string]any
	// change gives an attribute's second value where the derived one is no
	// good. Keys in it are paths, set together.
	change map[string]map[string]any
	// wires names the stored members of an attribute the policy does not
	// place, or the ones it moves beside its own.
	wires map[string]string
	// identity names the stored members that tell the elements of a list apart,
	// space separated. An element that changes one is another element, so it
	// does not get what the provider does not model on the old one.
	identity string
	// whole names stored objects that get no defaults: a write leaves out the
	// false and empty members of one, and means them.
	whole string
	// trueWhenAbsent names stored members the provider reads as true when they
	// are missing, space separated: a controller has to report those as false.
	trueWhenAbsent string
	// kept names attributes the controller will not clear, so a removal is an error.
	kept map[string]string
	// recreates names attributes whose change replaces the object, space separated.
	recreates string
	// refused names attributes whose removal is refused at plan, space separated.
	refused string
	// reimport names what the first plan after an import may change.
	reimport map[string]string
	// skip names attributes no case can cover, with the reason.
	skip map[string]string
	// inert names attributes whose other value changes nothing stored, with the reason.
	inert map[string]string
	// remains says why a destroy leaves the object on the controller.
	remains string
	// deletes is the command that deletes the object, where that is not a DELETE.
	deletes string
	// handle is the import ID, where that is not the id of the object.
	handle string
}

// lifecycleAnswer is one way a controller answers.
type lifecycleAnswer struct {
	name   string
	answer func(s *lifecycleSubject, doc map[string]any) map[string]any
}

var lifecycleAnswers = []lifecycleAnswer{
	{"echoes, sets in another order", func(s *lifecycleSubject, doc map[string]any) map[string]any {
		s.eachSet(doc, "", slices.Reverse[[]any])
		return doc
	}},
	{"omits empty values", func(s *lifecycleSubject, doc map[string]any) map[string]any {
		out, _ := withoutEmpty(doc, "", strings.Fields(s.trueWhenAbsent)).(map[string]any)
		return out
	}},
	{"fills defaults", func(s *lifecycleSubject, doc map[string]any) map[string]any {
		s.fillDefaults(doc, s.defaults, "")
		return doc
	}},
}

// lifecycleSubject is an object with what the schema and the policy say of it.
type lifecycleSubject struct {
	lifecycleObject
	typeName string
	section  string
	facts    map[string]schemaSnapshotFact
	wires    map[string][]string
	defaults map[string]any
	// sdkType names the stored object in metatest.Constraints.
	sdkType string
	// lost records which of identity did lose a member.
	lost sync.Map
	// recreated records which of recreates did replace the object.
	recreated sync.Map
}

func TestLifecycle(t *testing.T) {
	served := buildSchemaSnapshot(context.Background(), t).Resources
	policy, sdkTypes := lifecyclePolicyWires(t), lifecycleSDKTypes(t)
	names := map[string]bool{}
	for typeName, surface := range served {
		names[typeName] = true
		if typeName != "unifi_setting" {
			continue
		}
		delete(names, typeName)
		for path, fact := range surface.Attributes {
			if fact.NestingMode == "single" && !strings.Contains(path, ".") && path != "timeouts" {
				names[typeName+"."+path] = true
			}
		}
	}
	objects := lifecycleObjects()
	for name := range objects {
		if !names[name] {
			t.Errorf("the example %s matches no served resource or section", name)
		}
	}
	for name := range lifecycleUncovered {
		if !names[name] {
			t.Errorf("the exception %s matches no served resource or section", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		object, ok := objects[name]
		if ok == (lifecycleUncovered[name] != "") {
			t.Errorf("%s needs either an example in lifecycleObjects or a reason in lifecycleUncovered", name)
			continue
		}
		if !ok {
			continue
		}
		typeName, section, _ := strings.Cut(name, ".")
		s := &lifecycleSubject{
			lifecycleObject: object, typeName: typeName, section: section,
			facts: served[typeName].Attributes, wires: maps.Clone(policy[typeName]),
			sdkType: sdkTypes[strings.Replace(typeName, "_account", "_radius_user", 1)],
		}
		if section != "" {
			s.sdkType = "Setting" + strings.ReplaceAll(section, "_", "")
		}
		for path, wires := range object.wires {
			s.wires[path] = append(slices.Clone(s.wires[path]), strings.Fields(wires)...)
		}
		for path, fact := range s.facts {
			if fact.WriteOnly {
				s.wires[path] = s.wires[strings.TrimSuffix(path, "_wo")]
				s.wires[path+"_version"] = s.wires[path]
			}
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			t.Cleanup(func() {
				for _, path := range strings.Fields(s.recreates) {
					if _, ok := s.recreated.Load(path); !ok && !t.Failed() {
						t.Errorf("changing %s never replaced the object", path)
					}
				}
				for _, at := range strings.Fields(s.identity) {
					if _, lost := s.lost.Load(at); !lost && !t.Failed() {
						t.Errorf("no write lost an unmodelled member to %s", at)
					}
				}
			})
			s.run(t)
		})
	}
}

func (s *lifecycleSubject) run(t *testing.T) {
	if shape := s.derivedShape(t); shape != nil {
		s.shapes = append([]map[string]any{shape}, s.shapes...)
	}
	s.defaults = map[string]any{}
	for _, shape := range s.shapes {
		run := s.start(t, lifecycleAnswers[0])
		run.r.apply(t, shape)
		mergeDocs(s.defaults, run.stored(t))
	}
	from := map[string]int{}
	for path, fact := range s.facts {
		if !s.owns(path) || !fact.Required && !fact.Optional && fact.Kind != "block" || s.skip[path] != "" {
			continue
		}
		at := -1
		for i, shape := range s.shapes {
			if len(wireValues(shape, strings.Split(path, "."))) > 0 {
				at = i
			}
		}
		if at < 0 && path != "site" && !strings.HasPrefix(path, "timeouts") {
			t.Errorf("no example sets %s", path)
			continue
		}
		from[path] = at
	}
	if settingHides[s.section] {
		t.Run("hides what is not configured", s.hides)
	}
	for _, answer := range lifecycleAnswers {
		t.Run(answer.name, func(t *testing.T) {
			t.Parallel()
			for i, shape := range s.shapes {
				s.runShape(t, answer, i, shape, from)
			}
		})
	}
}

// hides configures no member of a section the controller holds in full.
func (s *lifecycleSubject) hides(t *testing.T) {
	run := s.start(t, lifecycleAnswers[0])
	for _, shape := range s.shapes {
		run.r.apply(t, shape)
	}
	run.r = newWireResource(t, run.c.url, s.typeName)
	run.r.apply(t, map[string]any{s.section: map[string]any{}})
	run.r.refresh(t)
	secretsOnly := slices.Contains([]string{"guest_access", "radius", "snmp"}, s.section)
	for name, value := range members(t, run.r.attr(t, s.section)) {
		if !value.IsNull() && (!secretsOnly || s.facts[s.section+"."+name].Sensitive) {
			t.Errorf("state holds %s = %s, which nobody configured", name, value)
		}
	}
}

// owns reports a path of this section, or any path of a whole resource.
func (s *lifecycleSubject) owns(path string) bool {
	if s.section == "" {
		return true
	}
	return strings.HasPrefix(path, s.section+".")
}

func (s *lifecycleSubject) runShape(
	t *testing.T, answer lifecycleAnswer, index int, shape map[string]any, from map[string]int,
) {
	run := s.start(t, answer)
	if !t.Run(fmt.Sprintf("shape %d", index), func(t *testing.T) { run.create(t, shape) }) {
		return
	}
	created := run.save(t)
	for _, path := range slices.Sorted(maps.Keys(from)) {
		if from[path] != index {
			continue
		}
		t.Run(path, func(t *testing.T) { run.changeAlone(t, created, shape, path) })
	}
	run.restore(created)
	t.Run(fmt.Sprintf("import shape %d", index), func(t *testing.T) { run.importBack(t, shape) })
	run.restore(created)
	t.Run(fmt.Sprintf("delete shape %d", index), func(t *testing.T) { run.delete(t) })
}

// lifecycleRun is one object on one controller.
type lifecycleRun struct {
	*lifecycleSubject
	collections []*wireCollection
	c           *wireController
	r           *wireResource
	// fills says the controller answers with its defaults, which are no change.
	fills bool
}

func (s *lifecycleSubject) start(t *testing.T, answer lifecycleAnswer) *lifecycleRun {
	t.Helper()
	run := &lifecycleRun{
		lifecycleSubject: s, collections: s.collections(),
		fills: answer.name == "fills defaults",
	}
	first, own := run.collections[0], run.collections[0].answer
	first.answer = func(doc map[string]any) {
		if own != nil {
			own(doc)
		}
		answered := answer.answer(s, jsonCopy(t, doc))
		clear(doc)
		maps.Copy(doc, answered)
	}
	if first.refuse == nil {
		first.refuse = s.refuseEmpty
	}
	run.c = newWireController(t, run.collections...)
	run.r = newWireResource(t, run.c.url, s.typeName)
	return run
}

// refuseEmpty answers a 0 or "" the controller's own pattern does not take.
func (s *lifecycleSubject) refuseEmpty(_ string, body map[string]any) string {
	return refusedEmpty(s.sdkType, body)
}

func refusedEmpty(sdkType string, body map[string]any) string {
	for _, wire := range slices.Sorted(maps.Keys(body)) {
		// The SDK names a nested object's type after its parent and member.
		inner := sdkType + strings.ReplaceAll(wire, "_", "")
		switch value := body[wire].(type) {
		case map[string]any:
			if refused := refusedEmpty(inner, value); refused != "" {
				return refused
			}
			continue
		case []any:
			for _, element := range value {
				object, _ := element.(map[string]any)
				if refused := refusedEmpty(inner, object); refused != "" {
					return refused
				}
			}
			continue
		}
		value := fmt.Sprint(body[wire])
		pattern := lifecycleConstraints()[strings.ToLower(sdkType)][wire].Pattern
		if pattern == "" || value != "0" && value != "" {
			continue
		}
		if !regexp.MustCompile(controllerregex.Anchored(pattern)).MatchString(value) {
			return fmt.Sprintf("api.err.InvalidValue: %s = %q", wire, value)
		}
	}
	return ""
}

// lifecycleConstraints is the SDK's rules by lower-case type name.
var lifecycleConstraints = sync.OnceValue(func() map[string]map[string]meta.Constraint {
	out := map[string]map[string]meta.Constraint{}
	for _, pkg := range []string{"unifi", "unifi/settings"} {
		for name, constraints := range metatest.Constraints(pkg) {
			out[strings.ToLower(name)] = constraints
		}
	}
	return out
})

func (run *lifecycleRun) create(t *testing.T, shape map[string]any) {
	run.r.apply(t, shape)
	run.r.requireNoChanges(t, shape)
	run.c.mu.Lock()
	defer run.c.mu.Unlock()
	for _, doc := range run.collections[0].docs {
		plantUnmodelled(doc)
	}
}

// changeAlone gives one attribute another value, removes it and puts it back.
// Defaults a controller fills in on the removal make the last step no change.
func (run *lifecycleRun) changeAlone(t *testing.T, created lifecycleState, shape map[string]any, path string) {
	run.restore(created)
	steps := strings.Split(path, ".")
	run.c.takeWrites()
	if changed, paths := run.changed(t, shape, path); changed != nil {
		run.step(t, changed, true, paths...)
	}
	if t.Failed() || run.facts[path].Required {
		return
	}
	run.restore(created)
	run.c.takeWrites()
	removed, ok := wireReplace(shape, steps, nil)
	config, _ := removed.(map[string]any)
	if !ok || !run.valid(t, config) {
		return
	}
	if slices.Contains(strings.Fields(run.refused), path) {
		text := protoErrorText(run.r.tryPlan(t, run.r.config(t, config)).Diagnostics)
		if !strings.Contains(text, steps[len(steps)-1]) {
			t.Errorf("removing %s should be refused at plan: %q", path, text)
		}
		return
	}
	if reason := run.kept[path]; reason != "" {
		diags, _ := run.r.tryApply(t, run.r.config(t, config))
		if text := protoErrorText(diags); !strings.Contains(text, steps[len(steps)-1]) {
			t.Errorf("removing %s should be reported, as %s: %q", path, reason, text)
		}
		return
	}
	run.step(t, config, false, path)
	if !t.Failed() && !run.fills {
		run.c.takeWrites()
		run.step(t, shape, false, path)
	}
}

// step applies config, which differs from the last one in paths alone. Another
// value has to change what is stored. A removal may leave it.
func (run *lifecycleRun) step(t *testing.T, config map[string]any, changed bool, paths ...string) {
	t.Helper()
	before := run.stored(t)
	run.r.apply(t, config)
	replaced := run.r.replaced || run.deleted(run.c.takeWrites())
	run.r.requireNoChanges(t, config)
	if replaced {
		for _, path := range paths {
			if slices.Contains(strings.Fields(run.recreates), path) {
				run.recreated.Store(path, true)
				return
			}
		}
		t.Errorf("changing %s replaced the object", paths)
		return
	}
	changes := storedChanges(before, run.stored(t))
	if name := paths[0]; changed && len(run.wires[name]) > 0 && !strings.HasSuffix(name, "_wo_version") {
		if inert := run.inert[name] != ""; inert != (len(changes) == 0) {
			t.Errorf("changing %s made %d changes on the controller, inert: %q", paths, len(changes), run.inert[name])
		}
	}
	for _, at := range slices.Sorted(maps.Keys(changes)) {
		may := func(path string) bool {
			if holder, unmodelled := strings.CutSuffix(at, ".future_key"); unmodelled {
				return run.replaces(path, holder)
			}
			return run.mayChange(path, at)
		}
		if !slices.ContainsFunc(paths, may) {
			t.Errorf("changing %s also changed %s on the controller: %s", paths, at, changes[at])
		}
	}
}

// deleted reports a write that deletes the object.
func (run *lifecycleRun) deleted(writes []wireRequest) bool {
	return slices.ContainsFunc(writes, func(w wireRequest) bool {
		return w.Method == "DELETE" || run.deletes != "" && strings.Contains(fmt.Sprint(w), run.deletes)
	})
}

func (run *lifecycleRun) importBack(t *testing.T, shape map[string]any) {
	imported := newWireResource(t, run.c.url, run.typeName)
	handle := run.handle
	if run.section != "" {
		handle = "default"
	}
	if handle == "" {
		docs, key := run.collections[0].docs, run.collections[0].idKey
		if key == "" {
			key = "_id"
		}
		handle, _ = docs[len(docs)-1][key].(string)
	}
	imported.importID(t, handle)
	before := run.stored(t)
	run.c.takeWrites()
	if run.section != "" {
		// A section is imported only once it is configured.
		imported.requireNoChanges(t, map[string]any{})
	} else {
		unreadable := false
		changes := imported.changes(t, shape)
		// A block the import reads in another form has every computed value planned anew.
		redeclared := slices.ContainsFunc(changes, func(change string) bool {
			at, what, _ := strings.Cut(change, ": ")
			names := attributeNamePattern.FindStringSubmatch(at)
			return what == "an element comes or goes" && names != nil && run.reimport[names[1]] != ""
		})
		for _, change := range changes {
			at, _, _ := strings.Cut(change, ": ")
			var names []string
			for _, name := range attributeNamePattern.FindAllStringSubmatch(at, -1) {
				names = append(names, name[1])
			}
			if !redeclared && run.reimport[strings.Join(names, ".")] == "" {
				t.Errorf("the plan after an import is not empty: %s", change)
			}
			unreadable = true
		}
		if !unreadable {
			return
		}
	}
	imported.apply(t, shape)
	imported.requireNoChanges(t, shape)
	for at, change := range storedChanges(before, run.stored(t)) {
		t.Errorf("applying the same configuration after an import changed %s: %s", at, change)
	}
}

func (run *lifecycleRun) delete(t *testing.T) {
	run.c.takeWrites()
	before := len(run.collections[0].docs)
	run.r.destroy(t)
	after, writes := len(run.collections[0].docs), run.c.takeWrites()
	switch {
	case run.section != "":
		if len(writes) > 0 {
			t.Errorf("a destroy wrote %v, want the settings left alone", writes)
		}
	case run.deletes != "":
		if !run.deleted(writes) {
			t.Errorf("a destroy wrote %v, want %s", writes, run.deletes)
		}
	case run.remains != "" && after != before:
		t.Errorf("a destroy removed the object, though %s", run.remains)
	case run.remains == "" && after != before-1:
		t.Errorf("the controller holds %d objects after a destroy, want %d", after, before-1)
	}
}

// lifecycleState is a controller and a Terraform state to go back to.
type lifecycleState struct {
	docs     [][]map[string]any
	copies   [][]map[string]any
	state    tftypes.Value
	identity *tfprotov6.ResourceIdentityData
	private  []byte
}

func (run *lifecycleRun) save(t *testing.T) lifecycleState {
	t.Helper()
	run.r.refresh(t)
	saved := lifecycleState{state: run.r.state, identity: run.r.identity, private: run.r.private}
	for _, col := range run.collections {
		copies := make([]map[string]any, len(col.docs))
		for i, doc := range col.docs {
			copies[i] = jsonCopy(t, doc)
		}
		saved.docs, saved.copies = append(saved.docs, slices.Clone(col.docs)), append(saved.copies, copies)
	}
	return saved
}

// restore refills the same documents, as some collections hold on to theirs.
func (run *lifecycleRun) restore(saved lifecycleState) {
	run.c.mu.Lock()
	defer run.c.mu.Unlock()
	run.r.state, run.r.identity, run.r.private = saved.state, saved.identity, saved.private
	for i, col := range run.collections {
		col.docs = slices.Clone(saved.docs[i])
		for j, doc := range col.docs {
			clear(doc)
			maps.Copy(doc, deepCopy(saved.copies[i][j]).(map[string]any)) //nolint:forcetypeassert // a copy of a map
		}
	}
}

// stored is the object, and every other document under its collection's name.
// Sets are sorted and empty values left out: a controller tells neither apart.
func (run *lifecycleRun) stored(t *testing.T) map[string]any {
	t.Helper()
	run.c.mu.Lock()
	defer run.c.mu.Unlock()
	out, others := map[string]any{}, map[string]any{}
	for i, col := range run.collections {
		for j, doc := range col.docs {
			doc := jsonCopy(t, doc)
			own := i == 0 && (run.section != "" || j == len(col.docs)-1)
			if !own {
				others[fmt.Sprintf("%s[%d]", filepath.Base(col.path), j)] = withoutEmpty(doc, "", nil)
				continue
			}
			delete(doc, "key")
			mergeDocs(out, doc)
		}
	}
	// A section's documents fill each other's members, so fill them together.
	if run.fills {
		run.fillDefaults(out, run.defaults, "")
	}
	out, _ = withoutEmpty(out, "", nil).(map[string]any)
	run.eachSet(out, "", func(set []any) {
		slices.SortFunc(set, func(a, b any) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	})
	maps.Copy(out, others)
	return out
}

// mayChange reports whether an attribute maps the stored member at, by itself,
// by one of its own members or by the object that holds it.
func (s *lifecycleSubject) mayChange(path, at string) bool {
	at = listIndexPattern.ReplaceAllString(at, "")
	covers := func(wires []string) bool {
		return slices.ContainsFunc(wires, func(wire string) bool {
			return at == wire || strings.HasPrefix(at, wire+".")
		})
	}
	for name, wires := range s.wires {
		if (name == path || strings.HasPrefix(name, path+".")) && covers(wires) {
			return true
		}
	}
	for holder := path; len(s.wires[path]) == 0 && strings.Contains(holder, "."); {
		holder = holder[:strings.LastIndex(holder, ".")]
		if len(s.wires[holder]) > 0 {
			return covers(s.wires[holder])
		}
	}
	return false
}

// replaces reports an attribute that identifies the elements of holder, or of a
// list they are in.
func (s *lifecycleSubject) replaces(path, holder string) bool {
	found := false
	for _, member := range strings.Fields(s.identity) {
		list := member[:strings.LastIndex(member, ".")]
		if (holder == list || strings.HasPrefix(holder, list+".")) && slices.Contains(s.wires[path], member) {
			s.lost.Store(member, true)
			found = true
		}
	}
	return found
}

// changed is shape with another valid value at path, and the paths that differ,
// or nil for an attribute that only holds others.
func (run *lifecycleRun) changed(t *testing.T, shape map[string]any, path string) (map[string]any, []string) {
	t.Helper()
	if values := run.change[path]; values != nil {
		out, paths := shape, []string{path}
		for at, value := range values {
			out = run.set(out, at, value)
			if at != path {
				paths = append(paths, at)
			}
		}
		if !run.valid(t, out) {
			t.Fatalf("the example change of %s is not valid", path)
		}
		return out, paths
	}
	fact := run.facts[path]
	switch {
	case path == "site": // the fake controller has one site
		return nil, nil
	case strings.HasPrefix(path, "timeouts."):
		return run.set(shape, path, "7m0s"), []string{path}
	case fact.NestingMode != "" || fact.Kind == "block":
		return nil, nil
	}
	was := wireValues(shape, strings.Split(path, "."))[0]
	for _, value := range append(neighbours(was), candidates(fact)...) {
		out := run.set(shape, path, value)
		if !reflect.DeepEqual(value, was) && run.valid(t, out) {
			return out, []string{path}
		}
	}
	t.Fatalf("no second value for %s; give one in lifecycle_examples_test.go", path)
	return nil, nil
}

// set puts a value at path, making the objects on the way.
func (s *lifecycleSubject) set(config map[string]any, path string, value any) map[string]any {
	name, rest, nested := strings.Cut(path, ".")
	return s.setAt(config, "", name, rest, nested, value)
}

func (s *lifecycleSubject) setAt(
	config map[string]any, prefix, name, rest string, nested bool, value any,
) map[string]any {
	if !nested {
		return merged(config, map[string]any{name: value})
	}
	inner, after, more := strings.Cut(rest, ".")
	at := prefix + name
	if mode := s.facts[at].NestingMode; mode == "list" || mode == "set" {
		elements, _ := config[name].([]any)
		if elements = slices.Clone(elements); len(elements) == 0 {
			elements = []any{map[string]any{}}
		}
		i := max(0, slices.IndexFunc(elements, func(element any) bool {
			return len(wireValues(element, strings.Split(rest, "."))) > 0
		}))
		held, _ := elements[i].(map[string]any)
		elements[i] = s.setAt(held, at+".", inner, after, more, value)
		return merged(config, map[string]any{name: elements})
	}
	held, _ := config[name].(map[string]any)
	if held == nil {
		held = map[string]any{}
	}
	return merged(config, map[string]any{name: s.setAt(held, at+".", inner, after, more, value)})
}

func (run *lifecycleRun) valid(t *testing.T, config map[string]any) bool {
	t.Helper()
	return len(validationErrors(t, run.r, config)) == 0
}

// validationErrors is each error's attribute path, "" for one without.
func validationErrors(t *testing.T, r *wireResource, config map[string]any) []string {
	t.Helper()
	resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, config)),
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	var out []string
	for _, d := range resp.Diagnostics {
		if d.Severity != tfprotov6.DiagnosticSeverityError {
			continue
		}
		var names []string
		for _, step := range d.Attribute.Steps() {
			if name, ok := step.(tftypes.AttributeName); ok {
				names = append(names, string(name))
			}
		}
		out = append(out, strings.Join(names, "."))
	}
	return out
}

// derivedShape is the last shape with every attribute that no shape sets, or
// nil when there is none.
func (s *lifecycleSubject) derivedShape(t *testing.T) map[string]any {
	t.Helper()
	run := s.start(t, lifecycleAnswers[0])
	shape := map[string]any{}
	if len(s.shapes) > 0 {
		shape = s.shapes[len(s.shapes)-1]
	}
	derived := false
	for _, path := range slices.Sorted(maps.Keys(s.facts)) {
		fact, steps := s.facts[path], strings.Split(path, ".")
		if !s.owns(path) || fact.NestingMode != "" || !fact.Required && !fact.Optional || s.skip[path] != "" ||
			path == "site" || steps[0] == "timeouts" ||
			slices.ContainsFunc(s.shapes, func(shape map[string]any) bool { return len(wireValues(shape, steps)) > 0 }) {
			continue
		}
		for _, value := range candidates(fact) {
			with := s.set(shape, path, value)
			if !slices.Contains(validationErrors(t, run.r, with), path) {
				shape, derived = with, true
				break
			}
		}
	}
	if !derived {
		return nil
	}
	if errors := validationErrors(t, run.r, shape); len(errors) > 0 {
		t.Fatalf("the derived configuration is refused at %q; give a shape in lifecycle_examples_test.go: %v", errors, shape)
	}
	return shape
}

var (
	attributeNamePattern = regexp.MustCompile(`AttributeName\("(\w+)"\)`)
	listIndexPattern     = regexp.MustCompile(`\[\d+\]`)

	oneOfPattern   = regexp.MustCompile(`must be one of: \[([^\]]*)\]`)
	betweenPattern = regexp.MustCompile(`between (-?\d+) and (\d+)`)
)

// candidates are values an attribute may take, read off its validators.
func candidates(fact schemaSnapshotFact) []any {
	number := strings.Contains(fact.Type, "number")
	var out []any
	for _, validator := range fact.Validators {
		if list := oneOfPattern.FindStringSubmatch(validator); list != nil {
			for _, quoted := range strings.Fields(list[1]) {
				if !number {
					out = append(out, strings.Trim(quoted, `"`))
				} else if n, err := strconv.Atoi(strings.Trim(quoted, `"`)); err == nil {
					out = append(out, n)
				}
			}
		} else if limits := betweenPattern.FindStringSubmatch(validator); limits != nil && number {
			low, _ := strconv.Atoi(limits[1])
			out = append(out, low+1, low+2)
		}
	}
	switch {
	case number:
		out = append(out, 3, 4, 20)
	case strings.Contains(fact.Type, "bool"):
		out = append(out, true, false)
	default:
		out = append(out, "lab", "10.0.0.5", "10.0.0.0/24", "00:00:5e:00:53:01", "5m0s", "10m0s", "ff0000", "#ff0000", "_lab._tcp", "GbE", "60", "en")
	}
	if strings.HasPrefix(fact.Type, "[") {
		for i := range out {
			out[i] = []any{out[i]}
		}
	}
	return out
}

// neighbours are values close to a valid one.
func neighbours(value any) []any {
	switch value := value.(type) {
	case bool:
		return []any{!value}
	case int:
		return []any{value + 1, value - 1}
	case float64:
		return []any{value + 1}
	case string:
		for i := len(value) - 1; i >= 0; i-- {
			replacement := byte('1')
			switch c := value[i]; {
			case c >= '1' && c <= '8':
				replacement = c + 1
			case c == '0', c == '9':
			case c == 'a', c == 'A':
				replacement = c + 1
			case c > 'a' && c <= 'z':
				replacement = 'a'
			case c > 'A' && c <= 'Z':
				replacement = 'A'
			default:
				continue
			}
			return []any{value[:i] + string(replacement) + value[i+1:]}
		}
	case []any:
		if len(value) == 0 {
			return nil
		}
		var out []any
		for _, last := range neighbours(value[len(value)-1]) {
			out = append(out, append(slices.Clone(value[:len(value)-1]), last))
		}
		if len(value) > 1 {
			out = append(out, value[:len(value)-1])
		}
		return out
	}
	return nil
}

// lifecyclePolicyWires reads where each attribute is stored from the policy,
// by resource type and attribute path.
func lifecyclePolicyWires(t *testing.T) map[string]map[string][]string {
	t.Helper()
	type field struct {
		Terraform  string  `json:"terraform_name"`
		Structural string  `json:"structural_name"`
		Fields     []field `json:"fields"`
		Members    []field `json:"members"`
	}
	out := map[string]map[string][]string{}
	paths, err := filepath.Glob(filepath.Join("..", "provider-codegen", "policy", "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no policy to read: %v", err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var policy struct {
			Kind      string  `json:"surface_kind"`
			Resource  string  `json:"resource"`
			Fields    []field `json:"fields"`
			Groupings []field `json:"groupings"`
			Owned     []field `json:"provider_owned"`
			Claims    []struct {
				Structural []string `json:"structural_names"`
				Terraform  []string `json:"terraform_members"`
			} `json:"claims"`
		}
		if err := json.Unmarshal(raw, &policy); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if policy.Kind != "managed_resource" {
			continue
		}
		wires := map[string][]string{}
		var walk func(fields []field, prefix, wirePrefix string)
		walk = func(fields []field, prefix, wirePrefix string) {
			for _, f := range fields {
				if f.Terraform == "" {
					f.Terraform = f.Structural
				}
				if f.Structural != "" {
					wires[prefix+f.Terraform] = append(wires[prefix+f.Terraform], wirePrefix+f.Structural)
					walk(f.Fields, prefix+f.Terraform+".", wirePrefix+f.Structural+".")
				} else {
					walk(f.Fields, prefix+f.Terraform+".", wirePrefix)
				}
				walk(f.Members, prefix+f.Terraform+".", wirePrefix)
			}
		}
		walk(policy.Fields, "", "")
		walk(policy.Groupings, "", "")
		for _, claim := range policy.Claims {
			for _, name := range claim.Terraform {
				wires[name] = append(wires[name], claim.Structural...)
			}
		}
		out[policy.Resource] = wires
	}
	out["unifi_account"] = out["unifi_radius_user"]
	return out
}

func (s *lifecycleSubject) factsAt(wire string) []schemaSnapshotFact {
	var out []schemaSnapshotFact
	for path, wires := range s.wires {
		if s.owns(path) && slices.Contains(wires, wire) {
			out = append(out, s.facts[path])
		}
	}
	return out
}

// fillDefaults adds the computed members a write left out, as a controller
// does with its own defaults. It makes up no reference to another object.
func (s *lifecycleSubject) fillDefaults(doc, defaults map[string]any, prefix string) {
	for key, value := range defaults {
		if strings.HasSuffix(key, "_id") || strings.HasSuffix(key, "_ids") || slices.Contains(strings.Fields(s.whole), prefix+key) {
			continue
		}
		held, ok := doc[key]
		if inner, isObject := value.(map[string]any); ok && isObject {
			if object, isObject := held.(map[string]any); isObject {
				s.fillDefaults(object, inner, prefix+key+".")
			}
			continue
		}
		facts := s.factsAt(prefix + key)
		if !ok && len(facts) > 0 && !slices.ContainsFunc(facts, func(f schemaSnapshotFact) bool { return !f.Computed }) {
			doc[key] = deepCopy(value)
		}
	}
}

// eachSet calls do on every stored list whose order means nothing.
func (s *lifecycleSubject) eachSet(value any, at string, do func(set []any)) {
	switch value := value.(type) {
	case map[string]any:
		for key, member := range value {
			s.eachSet(member, strings.TrimPrefix(at+"."+key, "."), do)
		}
	case []any:
		for _, element := range value {
			s.eachSet(element, at, do)
		}
		if slices.ContainsFunc(s.factsAt(at), func(f schemaSnapshotFact) bool {
			return f.NestingMode == "set" || strings.HasPrefix(f.Type, `["set"`)
		}) {
			do(value)
		}
	}
}

// withoutEmpty is value without its empty members, except those keep names.
func withoutEmpty(value any, at string, keep []string) any {
	switch value := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, member := range value {
			inner := strings.TrimPrefix(at+"."+key, ".")
			member = withoutEmpty(member, inner, keep)
			empty := member == nil || member == false || member == "" || member == float64(0) || reflect.DeepEqual(member, []any{})
			if !empty || slices.Contains(keep, inner) {
				out[key] = member
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, element := range value {
			out[i] = withoutEmpty(element, at, keep)
		}
		return out
	}
	return value
}

// plantUnmodelled adds a member the provider does not know to every object.
func plantUnmodelled(value any) {
	switch value := value.(type) {
	case map[string]any:
		for _, member := range value {
			plantUnmodelled(member)
		}
		value["future_key"] = "kept"
	case []any:
		for _, element := range value {
			plantUnmodelled(element)
		}
	}
}

// storedChanges says how two stored objects differ, by path without list
// indexes.
func storedChanges(before, after map[string]any) map[string]string {
	found := map[string]string{}
	storedDiff(before, after, "", found)
	return found
}

func storedDiff(before, after any, at string, found map[string]string) {
	if reflect.DeepEqual(before, after) {
		return
	}
	was, isObject := before.(map[string]any)
	is, isObject2 := after.(map[string]any)
	if isObject && isObject2 {
		for _, key := range storedKeys(was, is) {
			storedDiff(was[key], is[key], strings.TrimPrefix(at+"."+key, "."), found)
		}
		return
	}
	list, isList := before.([]any)
	list2, isList2 := after.([]any)
	if isList && isList2 && len(list) == len(list2) {
		for i := range list {
			storedDiff(list[i], list2[i], at, found)
		}
		return
	}
	found[at] = fmt.Sprintf("%v became %v", before, after)
}

func storedKeys(objects ...map[string]any) []string {
	var keys []string
	for _, object := range objects {
		keys = slices.AppendSeq(keys, maps.Keys(object))
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func mergeDocs(into, from map[string]any) {
	for key, value := range from {
		held, isObject := into[key].(map[string]any)
		more, isObject2 := value.(map[string]any)
		if isObject && isObject2 {
			mergeDocs(held, more)
			continue
		}
		into[key] = value
	}
}

func jsonCopy(t *testing.T, doc map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encode a stored object: %v", err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode a stored object: %v", err)
	}
	return out
}

func deepCopy(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for key, member := range value {
			out[key] = deepCopy(member)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, element := range value {
			out[i] = deepCopy(element)
		}
		return out
	}
	return value
}

// lifecycleSDKTypes is the SDK type each resource is written as.
func lifecycleSDKTypes(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "provider-codegen", "policy", "resource-decisions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var policy struct {
		Surfaces map[string]struct {
			SDKType string `json:"sdk_type"`
		} `json:"surfaces"`
	}
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for name, surface := range policy.Surfaces {
		out[name] = surface.SDKType
	}
	return out
}
