package unifi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// This harness drives a resource through the provider's protocol server
// against a controller that records every write, applying the checks Terraform
// core applies: a planned known value must come back unchanged from the apply.

var updateWire = flag.Bool("update-wire", false, "rewrite testdata/wire from the requests this build sends")

// wireCollection is one object collection of the recording controller.
type wireCollection struct {
	path string
	// writes is where the collection takes its writes, when not at path.
	writes string
	v1     bool
	docs   []map[string]any
	// answer edits a copy of a stored document before it is served.
	answer func(doc map[string]any)
	// owned members stay as stored, whatever a write that replaces a document says.
	owned []string
	// store edits a write's body before it is stored.
	store func(body map[string]any)
	// idKey is the member holding a document's id, "_id" when empty.
	idKey string
	// singleton holds one document: a POST replaces it and a DELETE names no id.
	singleton bool
	// bare answers a GET of the collection with its one document, not a list.
	bare bool
	// batch takes writes as arrays at <path>/batch.
	batch bool
	// reorder takes a PUT to <path>/batch-reorder, which answers with every document.
	reorder func(body map[string]any)
	// postMerges updates the document a POST names, as the v2 settings do.
	postMerges bool
	// missing answers this many POSTs with 404, storing nothing.
	missing int
	// status, when set, answers every request with that HTTP status.
	status int
	// refuse answers a write with this error instead, unless it is empty.
	refuse func(method string, body map[string]any) (apiError string)
	// unreadable refuses every read.
	unreadable bool
}

type wireRequest struct {
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Body   map[string]any `json:"body"`
	// Batch is the body of a write that sends an array.
	Batch []map[string]any `json:"batch,omitempty"`
}

type wireController struct {
	mu          sync.Mutex
	collections []*wireCollection
	writes      []wireRequest
	url         string
	// version is the release the controller reports, 10.6.101 when empty.
	version string
}

func newWireController(t *testing.T, collections ...*wireCollection) *wireController {
	t.Helper()
	c := &wireController{collections: collections}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c.handle(t, w, req)
	}))
	t.Cleanup(server.Close)
	c.url = server.URL
	return c
}

func (c *wireController) handle(t *testing.T, w http.ResponseWriter, req *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if req.URL.Path == "/proxy/network/status" {
		_, _ = fmt.Fprintf(w, `{"meta":{"server_version":%q}}`, cmp.Or(c.version, "10.6.101"))
		return
	}
	for _, col := range c.collections {
		at := col.path
		if col.writes != "" && req.Method != http.MethodGet {
			at = col.writes
		}
		rest, ok := strings.CutPrefix(req.URL.Path, "/proxy/network"+at)
		if !ok || (rest != "" && rest[0] != '/') {
			continue
		}
		c.serve(t, w, req, col, strings.TrimPrefix(rest, "/"))
		return
	}
	t.Errorf("the fake controller serves no %s %s", req.Method, req.URL.Path)
	w.WriteHeader(http.StatusNotFound)
}

func (c *wireController) serve(t *testing.T, w http.ResponseWriter, req *http.Request, col *wireCollection, id string) {
	if col.status != 0 {
		w.WriteHeader(col.status)
		return
	}
	idKey := col.idKey
	if idKey == "" {
		idKey = "_id"
	}
	served := func(doc map[string]any) map[string]any {
		out := maps.Clone(doc)
		if col.answer != nil {
			col.answer(out)
		}
		return out
	}
	reply := func(docs []map[string]any, one bool) {
		answers := make([]map[string]any, len(docs))
		for i, doc := range docs {
			answers[i] = served(doc)
		}
		var payload any = answers
		switch {
		case col.v1:
			payload = map[string]any{"meta": map[string]any{"rc": "ok"}, "data": answers}
		case one:
			payload = answers[0]
		}
		_ = json.NewEncoder(w).Encode(payload)
	}
	index := -1
	for i, doc := range col.docs {
		if id != "" && (doc[idKey] == id || doc["mac"] == id || doc["key"] == id) {
			index = i
		}
	}
	if col.batch && id == "batch_delete" {
		var ids []string
		if err := json.NewDecoder(req.Body).Decode(&ids); err != nil {
			t.Errorf("%s %s sent a body that is not an array of ids: %v", req.Method, req.URL.Path, err)
		}
		c.writes = append(c.writes, wireRequest{Method: req.Method, Path: strings.TrimPrefix(req.URL.Path, "/proxy/network")})
		col.docs = slices.DeleteFunc(col.docs, func(doc map[string]any) bool {
			held, _ := doc[idKey].(string)
			return slices.Contains(ids, held)
		})
		reply(nil, false)
		return
	}
	if col.batch && id == "batch" {
		c.serveBatch(t, w, req, col, idKey)
		return
	}
	if col.reorder != nil && id == "batch-reorder" {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Errorf("%s %s sent a body that is not an object: %v", req.Method, req.URL.Path, err)
		}
		c.writes = append(c.writes, wireRequest{
			Method: req.Method, Path: strings.TrimPrefix(req.URL.Path, "/proxy/network"), Body: body,
		})
		col.reorder(body)
		reply(col.docs, false)
		return
	}
	if (col.singleton || col.bare) && id == "" && len(col.docs) > 0 {
		index = 0
	}
	if req.Method == http.MethodGet && col.unreadable {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if req.Method == http.MethodGet && id == "" {
		reply(col.docs, col.bare)
		return
	}
	if req.Method != http.MethodPost && index < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch req.Method {
	case http.MethodGet:
		reply(col.docs[index:index+1], true)
	case http.MethodPost, http.MethodPut:
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Errorf("%s %s sent a body that is not an object: %v", req.Method, req.URL.Path, err)
		}
		c.writes = append(c.writes, wireRequest{
			Method: req.Method, Path: strings.TrimPrefix(req.URL.Path, "/proxy/network"), Body: maps.Clone(body),
		})
		if req.Method == http.MethodPost && col.missing > 0 {
			col.missing--
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if col.refuse != nil {
			if apiError := col.refuse(req.Method, body); apiError != "" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "error", "msg": apiError}, "data": []any{}})
				return
			}
		}
		if col.store != nil {
			col.store(body)
		}
		if req.Method == http.MethodPost && !col.postMerges {
			body[idKey] = fmt.Sprintf("%024x", len(col.docs)+1)
			if col.singleton && len(col.docs) > 0 {
				body[idKey] = col.docs[0][idKey]
				col.docs = nil
			}
			col.docs = append(col.docs, body)
			index = len(col.docs) - 1
		} else {
			if !col.v1 && !col.postMerges {
				kept := map[string]any{idKey: id}
				for _, name := range col.owned {
					if value, held := col.docs[index][name]; held {
						kept[name] = value
						delete(body, name)
					}
				}
				col.docs[index] = kept
			}
			maps.Copy(col.docs[index], body)
		}
		reply(col.docs[index:index+1], true)
	case http.MethodDelete:
		var body map[string]any
		if sent, _ := io.ReadAll(req.Body); len(sent) > 0 {
			if err := json.Unmarshal(sent, &body); err != nil {
				t.Errorf("%s %s sent a body that is not an object: %v", req.Method, req.URL.Path, err)
			}
		}
		c.writes = append(c.writes, wireRequest{
			Method: req.Method, Path: strings.TrimPrefix(req.URL.Path, "/proxy/network"), Body: body,
		})
		col.docs = append(col.docs[:index], col.docs[index+1:]...)
		reply(nil, false)
	}
}

// serveBatch stores each element of an array write and answers with them.
func (c *wireController) serveBatch(
	t *testing.T, w http.ResponseWriter, req *http.Request, col *wireCollection, idKey string,
) {
	var bodies []map[string]any
	if err := json.NewDecoder(req.Body).Decode(&bodies); err != nil {
		t.Errorf("%s %s sent a body that is not an array of objects: %v", req.Method, req.URL.Path, err)
	}
	recorded := make([]map[string]any, len(bodies))
	for i, body := range bodies {
		recorded[i] = maps.Clone(body)
	}
	c.writes = append(c.writes, wireRequest{
		Method: req.Method, Path: strings.TrimPrefix(req.URL.Path, "/proxy/network"), Batch: recorded,
	})
	answers := []map[string]any{}
	for _, body := range bodies {
		if col.store != nil {
			col.store(body)
		}
		at := len(col.docs)
		if req.Method == http.MethodPost {
			body[idKey] = fmt.Sprintf("%024x", len(col.docs)+1)
			col.docs = append(col.docs, body)
		} else {
			at = slices.IndexFunc(col.docs, func(doc map[string]any) bool { return doc[idKey] == body[idKey] })
			if at < 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			col.docs[at] = body
		}
		answer := maps.Clone(col.docs[at])
		if col.answer != nil {
			col.answer(answer)
		}
		answers = append(answers, answer)
	}
	_ = json.NewEncoder(w).Encode(answers)
}

// takeWrites returns the writes since the last call.
func (c *wireController) takeWrites() []wireRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	taken := c.writes
	c.writes = nil
	return taken
}

// wireResource is one resource instance as core holds it.
type wireResource struct {
	server   tfprotov6.ProviderServer
	typeName string
	schema   *tfprotov6.Schema
	typ      tftypes.Object

	state    tftypes.Value
	identity *tfprotov6.ResourceIdentityData
	private  []byte

	// afterPlan runs between an apply's plan and its writes.
	afterPlan func()
	// replaced says the last apply destroyed the object to make another.
	replaced bool
}

// servedSchemas is built once: it takes longer than everything else a test does.
var servedSchemas = sync.OnceValues(func() (*tfprotov6.GetProviderSchemaResponse, error) {
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		return nil, err
	}
	return server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
})

func newWireResource(t *testing.T, controllerURL, typeName string) *wireResource {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}
	schemas, err := servedSchemas()
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	providerType, ok := schemas.Provider.ValueType().(tftypes.Object)
	if !ok {
		t.Fatal("the provider schema is not an object")
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: protoObject(t, providerType, map[string]tftypes.Value{
			"api_url": tftypes.NewValue(tftypes.String, controllerURL),
			"api_key": tftypes.NewValue(tftypes.String, "test-key"),
		}),
	})
	if err != nil {
		t.Fatalf("ConfigureProvider: %v", err)
	}
	requireNoProtoErrors(t, "ConfigureProvider", configured.Diagnostics)
	schema := schemas.ResourceSchemas[typeName]
	typ, ok := schema.ValueType().(tftypes.Object)
	if !ok {
		t.Fatalf("the %s schema is not an object", typeName)
	}
	return &wireResource{
		server: server, typeName: typeName, schema: schema, typ: typ,
		state: tftypes.NewValue(typ, nil),
	}
}

// config builds a configuration from JSON-shaped values, everything else null,
// except that core hands an absent list block over as an empty list.
func (r *wireResource) config(t *testing.T, set map[string]any) tftypes.Value {
	t.Helper()
	for _, block := range r.schema.Block.BlockTypes {
		if _, ok := set[block.TypeName]; !ok && block.Nesting == tfprotov6.SchemaNestedBlockNestingModeList {
			set = merged(set, map[string]any{block.TypeName: []any{}})
		}
	}
	return tfValue(t, r.typ, set)
}

func tfValue(t *testing.T, typ tftypes.Type, value any) tftypes.Value {
	t.Helper()
	if value == nil {
		return tftypes.NewValue(typ, nil)
	}
	elements := func(element tftypes.Type) []tftypes.Value {
		var out []tftypes.Value
		for _, v := range value.([]any) { //nolint:forcetypeassert // a test table value of the wrong shape should fail loudly
			out = append(out, tfValue(t, element, v))
		}
		return out
	}
	switch typ := typ.(type) {
	case tftypes.Object:
		set, _ := value.(map[string]any)
		for name := range set {
			if _, ok := typ.AttributeTypes[name]; !ok {
				t.Fatalf("the schema has no attribute %q", name)
			}
		}
		members := map[string]tftypes.Value{}
		for name, member := range typ.AttributeTypes {
			members[name] = tfValue(t, member, set[name])
		}
		return tftypes.NewValue(typ, members)
	case tftypes.List:
		return tftypes.NewValue(typ, elements(typ.ElementType))
	case tftypes.Set:
		return tftypes.NewValue(typ, elements(typ.ElementType))
	default:
		return tftypes.NewValue(typ, value)
	}
}

// plan refreshes nothing; it proposes what core would and returns the plan.
func (r *wireResource) plan(t *testing.T, config tftypes.Value) (tftypes.Value, *tfprotov6.PlanResourceChangeResponse) {
	t.Helper()
	resp := r.tryPlan(t, config)
	requireNoProtoErrors(t, "PlanResourceChange", resp.Diagnostics)
	planned, err := resp.PlannedState.Unmarshal(r.typ)
	if err != nil {
		t.Fatalf("decode the plan: %v", err)
	}
	return planned, resp
}

func (r *wireResource) tryPlan(t *testing.T, config tftypes.Value) *tfprotov6.PlanResourceChangeResponse {
	t.Helper()
	proposed := proposedObject(t, r.schema.Block, r.state, config)
	resp, err := r.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         r.typeName,
		PriorState:       dynamicValue(t, r.typ, r.state),
		ProposedNewState: dynamicValue(t, r.typ, proposed),
		Config:           dynamicValue(t, r.typ, config),
		PriorPrivate:     r.private,
		PriorIdentity:    r.identity,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	return resp
}

// tryApply validates, plans and applies config, and returns the apply's
// diagnostics with any value core would refuse as an inconsistent result. A
// plan that needs a replacement destroys the object first.
func (r *wireResource) tryApply(t *testing.T, config tftypes.Value) (diags []*tfprotov6.Diagnostic, inconsistent []string) {
	t.Helper()
	ctx := context.Background()
	valid, err := r.server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: r.typeName, Config: dynamicValue(t, r.typ, config),
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	requireNoProtoErrors(t, "ValidateResourceConfig", valid.Diagnostics)
	planned, plan := r.plan(t, config)
	r.replaced = replaces(r.state, planned, plan.RequiresReplace)
	if r.replaced {
		r.destroy(t)
		r.state, r.identity, r.private = tftypes.NewValue(r.typ, nil), nil, nil
		planned, plan = r.plan(t, config)
	}
	if r.afterPlan != nil {
		r.afterPlan()
	}
	applied, err := r.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:        r.typeName,
		PriorState:      dynamicValue(t, r.typ, r.state),
		PlannedState:    plan.PlannedState,
		Config:          dynamicValue(t, r.typ, config),
		PlannedPrivate:  plan.PlannedPrivate,
		PlannedIdentity: plan.PlannedIdentity,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange: %v", err)
	}
	state, err := applied.NewState.Unmarshal(r.typ)
	if err != nil {
		t.Fatalf("decode the new state: %v", err)
	}
	r.state, r.identity, r.private = state, applied.NewIdentity, applied.Private
	return applied.Diagnostics, inconsistencies(t, planned, state)
}

// replaces keeps to core's rule: a path that needs a replacement counts only
// when its value changes.
func replaces(state, planned tftypes.Value, paths []*tftypes.AttributePath) bool {
	return !state.IsNull() && slices.ContainsFunc(paths, func(at *tftypes.AttributePath) bool {
		before, _, _ := tftypes.WalkAttributePath(state, at)
		after, _, _ := tftypes.WalkAttributePath(planned, at)
		held, ok := before.(tftypes.Value)
		next, also := after.(tftypes.Value)
		return ok != also || ok && !held.Equal(next)
	})
}

func (r *wireResource) apply(t *testing.T, set map[string]any) {
	t.Helper()
	diags, inconsistent := r.tryApply(t, r.config(t, set))
	requireNoProtoErrors(t, "ApplyResourceChange", diags)
	for _, problem := range inconsistent {
		t.Errorf("inconsistent result after apply: %s", problem)
	}
}

// destroy plans and applies the resource's removal.
func (r *wireResource) destroy(t *testing.T) []*tfprotov6.Diagnostic {
	t.Helper()
	diags := r.tryDestroy(t)
	requireNoProtoErrors(t, "ApplyResourceChange", diags)
	return diags
}

func (r *wireResource) tryDestroy(t *testing.T) []*tfprotov6.Diagnostic {
	t.Helper()
	ctx := context.Background()
	gone := dynamicValue(t, r.typ, tftypes.NewValue(r.typ, nil))
	plan, err := r.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: r.typeName, PriorState: dynamicValue(t, r.typ, r.state), ProposedNewState: gone, Config: gone,
		PriorPrivate: r.private, PriorIdentity: r.identity,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	requireNoProtoErrors(t, "PlanResourceChange", plan.Diagnostics)
	applied, err := r.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: r.typeName, PriorState: dynamicValue(t, r.typ, r.state), PlannedState: gone, Config: gone,
		PlannedPrivate: plan.PlannedPrivate, PlannedIdentity: plan.PlannedIdentity,
	})
	if err != nil {
		t.Fatalf("ApplyResourceChange: %v", err)
	}
	return applied.Diagnostics
}

func (r *wireResource) refresh(t *testing.T) {
	t.Helper()
	resp, err := r.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:        r.typeName,
		CurrentState:    dynamicValue(t, r.typ, r.state),
		CurrentIdentity: r.identity,
		Private:         r.private,
	})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	requireNoProtoErrors(t, "ReadResource", resp.Diagnostics)
	state, err := resp.NewState.Unmarshal(r.typ)
	if err != nil {
		t.Fatalf("decode the refreshed state: %v", err)
	}
	r.state, r.identity, r.private = state, resp.NewIdentity, resp.Private
}

func (r *wireResource) importID(t *testing.T, id string) {
	t.Helper()
	r.importBy(t, &tfprotov6.ImportResourceStateRequest{ID: id})
}

func (r *wireResource) importBy(t *testing.T, req *tfprotov6.ImportResourceStateRequest) {
	t.Helper()
	req.TypeName = r.typeName
	resp, err := r.server.ImportResourceState(context.Background(), req)
	if err != nil {
		t.Fatalf("ImportResourceState: %v", err)
	}
	requireNoProtoErrors(t, "ImportResourceState", resp.Diagnostics)
	imported := resp.ImportedResources[0]
	state, err := imported.State.Unmarshal(r.typ)
	if err != nil {
		t.Fatalf("decode the imported state: %v", err)
	}
	r.state, r.identity, r.private = state, imported.Identity, imported.Private
	r.refresh(t)
}

// changes refreshes, plans config and lists what the plan would change. The
// framework marks unset computed attributes unknown once anything else
// differs, so those count only when nothing else does.
func (r *wireResource) changes(t *testing.T, set map[string]any) []string {
	t.Helper()
	r.refresh(t)
	planned, _ := r.plan(t, r.config(t, set))
	diffs, err := r.state.Diff(planned)
	if err != nil {
		t.Fatalf("diff the plan: %v", err)
	}
	var known, unknown []string
	for _, d := range diffs {
		switch {
		case isSetElement(d.Path):
			change := fmt.Sprintf("%s: an element comes or goes", d.Path.WithoutLastStep())
			if d.Value1 == nil && d.Value2.IsFullyKnown() {
				known = append(known, change)
			} else {
				unknown = append(unknown, change)
			}
		case len(d.Path.Steps()) == 0, d.Value1 == nil, d.Value2 == nil:
		case !d.Value2.IsFullyKnown():
			unknown = append(unknown, d.String())
		case unknownParent(planned, d.Path):
		case !hasDeeperDiff(diffs, d.Path):
			known = append(known, d.String())
		}
	}
	if len(known) > 0 {
		return known
	}
	return unknown
}

// isSetElement reports a diff that is a whole element of a set. A set that
// changes has no diff of its own, only these, each on one side.
func isSetElement(at *tftypes.AttributePath) bool {
	steps := at.Steps()
	first := slices.IndexFunc(steps, func(step tftypes.AttributePathStep) bool {
		_, ok := step.(tftypes.ElementKeyValue)
		return ok
	})
	return first >= 0 && first == len(steps)-1
}

func (r *wireResource) requireNoChanges(t *testing.T, set map[string]any) {
	t.Helper()
	for _, change := range r.changes(t, set) {
		t.Errorf("the plan is not empty: %s", change)
	}
}

// attr decodes one top-level attribute of the state.
func (r *wireResource) attr(t *testing.T, name string) tftypes.Value {
	t.Helper()
	var members map[string]tftypes.Value
	if err := r.state.As(&members); err != nil {
		t.Fatalf("decode the state: %v", err)
	}
	value, ok := members[name]
	if !ok {
		t.Fatalf("the state has no attribute %q", name)
	}
	return value
}

func (r *wireResource) requireAttr(t *testing.T, name string, want any) {
	t.Helper()
	got := r.attr(t, name)
	if !got.Equal(tfValue(t, r.typ.AttributeTypes[name], want)) {
		t.Errorf("%s = %s, want %v", name, got, want)
	}
}

// inconsistencies lists every known planned value the new state changed, the
// comparison core makes after an apply.
func inconsistencies(t *testing.T, planned, state tftypes.Value) []string {
	t.Helper()
	diffs, err := planned.Diff(state)
	if err != nil {
		t.Fatalf("diff the result: %v", err)
	}
	var out []string
	for _, d := range diffs {
		if d.Value1 == nil || d.Value2 == nil || !d.Value1.IsFullyKnown() || len(d.Path.Steps()) == 0 {
			continue
		}
		if !unknownParent(planned, d.Path) {
			out = append(out, d.String())
		}
	}
	return out
}

func unknownParent(planned tftypes.Value, at *tftypes.AttributePath) bool {
	parent, _, err := tftypes.WalkAttributePath(planned, at.WithoutLastStep())
	value, ok := parent.(tftypes.Value)
	return err == nil && ok && !value.IsKnown()
}

// hasDeeperDiff reports a diff that only repeats one of its members'. A value
// that came or went whole has members on one side only, which do not count.
func hasDeeperDiff(diffs []tftypes.ValueDiff, at *tftypes.AttributePath) bool {
	return slices.ContainsFunc(diffs, func(d tftypes.ValueDiff) bool {
		steps := d.Path.Steps()
		return d.Value1 != nil && d.Value2 != nil && len(steps) > len(at.Steps()) &&
			tftypes.NewAttributePathWithSteps(steps[:len(at.Steps())]).Equal(at)
	})
}

// proposedObject merges prior and config as core's ProposedNew does.
func proposedObject(t *testing.T, block *tfprotov6.SchemaBlock, prior, config tftypes.Value) tftypes.Value {
	t.Helper()
	was, set := members(t, prior), members(t, config)
	if set == nil {
		return config
	}
	out := proposedMembers(t, block.Attributes, was, set)
	for _, nested := range block.BlockTypes {
		out[nested.TypeName] = proposedSet(t, nested, was[nested.TypeName], set[nested.TypeName])
	}
	return tftypes.NewValue(config.Type(), out)
}

// proposedSet pairs each configured element with a prior one that differs only
// in what the provider computed, and carries those values over.
func proposedSet(t *testing.T, nested *tfprotov6.SchemaNestedBlock, prior, config tftypes.Value) tftypes.Value {
	t.Helper()
	if nested.Nesting == tfprotov6.SchemaNestedBlockNestingModeList {
		return proposedList(t, nested, prior, config)
	}
	if nested.Nesting != tfprotov6.SchemaNestedBlockNestingModeSet || config.IsNull() || !config.IsKnown() ||
		prior.Type() == nil || prior.IsNull() {
		return config
	}
	var was, set []tftypes.Value
	if err := prior.As(&was); err != nil {
		t.Fatalf("decode a set: %v", err)
	}
	if err := config.As(&set); err != nil {
		t.Fatalf("decode a set: %v", err)
	}
	out := make([]tftypes.Value, len(set))
	for i, element := range set {
		out[i] = element
		configured := members(t, element)
		for _, candidate := range was {
			held := members(t, candidate)
			if slices.ContainsFunc(nested.Block.Attributes, func(a *tfprotov6.SchemaAttribute) bool {
				value := configured[a.Name]
				return !value.Equal(held[a.Name]) && (!a.Computed || !value.IsNull())
			}) {
				continue
			}
			out[i] = tftypes.NewValue(element.Type(), proposedMembers(t, nested.Block.Attributes, held, configured))
			break
		}
	}
	return tftypes.NewValue(config.Type(), out)
}

// proposedList pairs list blocks by position.
func proposedList(t *testing.T, nested *tfprotov6.SchemaNestedBlock, prior, config tftypes.Value) tftypes.Value {
	t.Helper()
	if config.IsNull() || !config.IsKnown() || prior.Type() == nil || prior.IsNull() {
		return config
	}
	var was, set []tftypes.Value
	if err := prior.As(&was); err != nil {
		t.Fatalf("decode a list: %v", err)
	}
	if err := config.As(&set); err != nil {
		t.Fatalf("decode a list: %v", err)
	}
	out := make([]tftypes.Value, len(set))
	for i, element := range set {
		out[i] = element
		if i < len(was) {
			out[i] = tftypes.NewValue(element.Type(),
				proposedMembers(t, nested.Block.Attributes, members(t, was[i]), members(t, element)))
		}
	}
	return tftypes.NewValue(config.Type(), out)
}

func proposedMembers(
	t *testing.T, attributes []*tfprotov6.SchemaAttribute, was, set map[string]tftypes.Value,
) map[string]tftypes.Value {
	t.Helper()
	out := map[string]tftypes.Value{}
	for _, attribute := range attributes {
		value := set[attribute.Name]
		before, known := was[attribute.Name]
		nested := attribute.NestedType
		switch {
		case attribute.WriteOnly:
			value = tftypes.NewValue(value.Type(), nil)
		case value.IsNull():
			if attribute.Computed && known && (!attribute.Optional || !configuredOnce(t, nested, before)) {
				value = before
			}
		case nested != nil && nested.Nesting == tfprotov6.SchemaObjectNestingModeSingle && value.IsKnown():
			value = tftypes.NewValue(value.Type(),
				proposedMembers(t, nested.Attributes, members(t, before), members(t, value)))
		}
		out[attribute.Name] = value
	}
	return out
}

// configuredOnce reports whether a nested value holds something only a
// configuration can have set, which makes core propose null for it.
func configuredOnce(t *testing.T, nested *tfprotov6.SchemaObject, value tftypes.Value) bool {
	t.Helper()
	if nested == nil || nested.Nesting != tfprotov6.SchemaObjectNestingModeSingle {
		return false
	}
	held := members(t, value)
	for _, attribute := range nested.Attributes {
		if member, ok := held[attribute.Name]; ok && !attribute.Computed && !member.IsNull() {
			return true
		}
	}
	return false
}

func members(t *testing.T, value tftypes.Value) map[string]tftypes.Value {
	t.Helper()
	if value.Type() == nil || value.IsNull() || !value.IsKnown() {
		return nil
	}
	var out map[string]tftypes.Value
	if err := value.As(&out); err != nil {
		t.Fatalf("decode an object: %v", err)
	}
	return out
}

// wireStep is one apply of a recorded scenario.
type wireStep struct {
	name   string
	config map[string]any
}

// requireWire applies each step, checks that an unchanged configuration then
// plans nothing, and compares every write with testdata/wire/<name>.json.
// A step named in unsettled is only recorded: today it ends in an inconsistent
// result or plans again.
func requireWire(t *testing.T, name string, c *wireController, r *wireResource, steps []wireStep, unsettled ...string) {
	t.Helper()
	known := map[string]string{}
	for _, step := range unsettled {
		known[step] = "inconsistent result, or plans again"
	}
	requireWireExcept(t, name, c, r, steps, known)
}

// requireWireExcept is requireWire for a scenario with steps that are known not
// to settle, each with the reason. Their writes are recorded like any other,
// and a listed step that settles after all fails the test.
func requireWireExcept(
	t *testing.T, name string, c *wireController, r *wireResource, steps []wireStep, unsettled map[string]string,
) {
	t.Helper()
	recorded := make([]struct {
		Step   string        `json:"step"`
		Writes []wireRequest `json:"writes"`
	}, len(steps))
	for i, step := range steps {
		diags, problems := r.tryApply(t, r.config(t, step.config))
		_, known := unsettled[step.name]
		if known {
			// A patched resource names what it could not store; that is the step's outcome.
			diags = slices.DeleteFunc(diags, notStored)
		}
		requireNoProtoErrors(t, step.name, diags)
		recorded[i].Step, recorded[i].Writes = step.name, c.takeWrites()
		problems = append(problems, r.changes(t, step.config)...)
		if known {
			if len(problems) == 0 {
				t.Errorf("step %q settles, so it needs no exception", step.name)
			}
			continue
		}
		for _, problem := range problems {
			t.Errorf("step %q does not settle: %s", step.name, problem)
		}
	}
	got, err := json.MarshalIndent(recorded, "", "  ")
	if err != nil {
		t.Fatalf("encode the requests: %v", err)
	}
	got = append(got, '\n')
	golden := filepath.Join("testdata", "wire", name+".json")
	if *updateWire {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatalf("write %s: %v", golden, err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read %s: %v (run with -update-wire to record it)", golden, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the requests differ from %s; got:\n%s", golden, got)
	}
}

func notStored(d *tfprotov6.Diagnostic) bool {
	return strings.HasSuffix(d.Summary, " Not Stored As Configured")
}

// A plan that only removes a whole object is not an empty plan.
func TestWireHarnessSeesARemovedObject(t *testing.T) {
	c := newWireController(t, &wireCollection{path: "/api/s/default/rest/portforward", v1: true})
	r := newWireResource(t, c.url, "unifi_port_forward")
	base := map[string]any{
		"name": "web", "forward": map[string]any{"ip": "10.0.0.2", "port": "80"},
		"wan": map[string]any{"interface": "wan", "port": "80"},
	}
	r.apply(t, merged(base, map[string]any{"source_limiting": map[string]any{"ip": "10.0.0.9"}}))
	if len(r.changes(t, base)) == 0 {
		t.Error("removing source_limiting plans nothing")
	}
}

// A set element that comes or goes is a change, though the set has no diff of
// its own.
func TestWireHarnessSeesASetElement(t *testing.T) {
	c := newWireController(t, storedSwitch())
	r := newWireResource(t, c.url, "unifi_device")
	r.apply(t, withPorts(portBlock(1, "uplink")))
	for name, config := range map[string]map[string]any{
		"changed": withPorts(portBlock(1, "trunk")), "removed": deviceBase(), "added": withPorts(portBlock(1, "uplink"), portBlock(2, "printer")),
	} {
		requireChangeOf(t, r.changes(t, config), "port_override")
		if t.Failed() {
			t.Fatalf("a port that is %s plans nothing", name)
		}
	}
}
