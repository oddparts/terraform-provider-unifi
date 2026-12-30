package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
	uitypes "oddparts.dev/go-unifi/unifi/types"
)

// A write replaces a stored list or nested object whole, and the SDK's structs
// drop the members they do not know. An update that sends one therefore reads
// what is stored and carries those members over, element by element.

// elementRule says how to treat the objects at one dotted wire path.
type elementRule struct {
	// by names the members that identify a list element, space separated. A
	// list without any is replaced as it is sent.
	by string
	// besides names members the SDK knows and this provider does not manage.
	besides string
	// fresh names members the configuration cannot set, whose stored value
	// goes before the one sent.
	fresh string
}

type keepRules map[string]elementRule

type (
	jsonObject          = map[string]any
	patchFunc[S, P any] func(ctx context.Context, site, id string, p *P) (*S, error)
	getFunc[S any]      func(ctx context.Context, site, id string) (*S, error)
)

// keepingV1 is patch for an object of a rest collection, which merges a write
// into the object but replaces each member of it.
func keepingV1[S, P any](
	client *ui.ApiClient, collection string, patch patchFunc[S, P], get getFunc[S], rules keepRules,
) patchFunc[S, P] {
	return func(ctx context.Context, site, id string, p *P) (*S, error) {
		body, err := wireMembers(p)
		if err != nil || !rules.need(reflect.TypeFor[P](), body) {
			return patch(ctx, site, id, p)
		}
		api := "api/s/" + url.PathEscape(site)
		path := api + "/rest/" + collection + "/" + url.PathEscape(id)
		from := path
		if collection == "device" {
			from = api + "/stat/device" // which lists them all
		}
		stored, err := storedV1(ctx, client, from, id)
		if err != nil {
			return nil, err
		}
		if err := rules.keep(reflect.TypeFor[P](), body, stored); err != nil {
			return nil, err
		}
		if encoded, err := json.Marshal(body); err != nil || uitypes.HasDelete(encoded) {
			return patch(ctx, site, id, p) // which says that it cannot delete a member
		}
		var answer struct {
			Data []*S `json:"data"`
		}
		if err := client.Do(ctx, http.MethodPut, path, body, &answer); err != nil {
			return nil, err
		}
		if len(answer.Data) == 0 {
			return get(ctx, site, id)
		}
		return answer.Data[0], nil
	}
}

func storedV1(ctx context.Context, client *ui.ApiClient, path, id string) (jsonObject, error) {
	var held struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := client.Do(ctx, http.MethodGet, path, nil, &held); err != nil {
		return nil, err
	}
	return pick(held.Data, func(object jsonObject) bool { return object["_id"] == id })
}

// pick is the first of the stored objects that is wanted.
func pick(all []json.RawMessage, wanted func(jsonObject) bool) (jsonObject, error) {
	for _, raw := range all {
		if object, err := wireMembers(raw); err != nil || wanted(object) {
			return object, err
		}
	}
	return nil, &ui.NotFoundError{}
}

// keepingV2 is patch for an object of a v2 collection, where a write replaces
// the object, so the patch goes over the stored one.
func keepingV2[S, P any](
	client *ui.ApiClient, collection string, patch patchFunc[S, P], get getFunc[S], rules keepRules,
) patchFunc[S, P] {
	return func(ctx context.Context, site, id string, p *P) (*S, error) {
		body, err := wireMembers(p)
		if err != nil || !rules.need(reflect.TypeFor[P](), body) {
			return patch(ctx, site, id, p)
		}
		path := "v2/api/site/" + url.PathEscape(site) + "/" + collection
		var all []json.RawMessage
		if err := client.Do(ctx, http.MethodGet, path, nil, &all); err != nil {
			return nil, err
		}
		stored, err := pick(all, func(object jsonObject) bool { return object["_id"] == id || object["id"] == id })
		if err != nil {
			return nil, err
		}
		if err := rules.keep(reflect.TypeFor[P](), body, stored); err != nil {
			return nil, err
		}
		overlay(stored, body)
		var answer json.RawMessage
		if err := client.Do(ctx, http.MethodPut, path+"/"+url.PathEscape(id), stored, &answer); err != nil {
			return nil, err
		}
		if echoed, err := wireMembers(answer); err != nil || echoed["_id"] == nil && echoed["id"] == nil {
			return get(ctx, site, id) // not every write answers with the object
		}
		out := new(S)
		return out, json.Unmarshal(answer, out)
	}
}

// overlay merges patch into stored as the SDK does: objects member by member,
// everything else replaced.
func overlay(stored, patch jsonObject) {
	for name, value := range patch {
		if isDelete(value) {
			delete(stored, name)
			continue
		}
		over, ok := value.(jsonObject)
		if !ok {
			stored[name] = value
			continue
		}
		under, ok := stored[name].(jsonObject)
		if !ok {
			under = jsonObject{}
			stored[name] = under
		}
		overlay(under, over)
	}
}

func isDelete(value any) bool {
	text, ok := value.(string)
	return ok && uitypes.IsDelete(json.RawMessage(`"`+text+`"`))
}

// encodedPatch is a section patch already in wire form.
type encodedPatch struct {
	key     string
	members jsonObject
}

func (p encodedPatch) SettingKey() string { return p.key }

func (p encodedPatch) MarshalJSON() ([]byte, error) { return json.Marshal(p.members) }

// settingRules is keyed by section.
var settingRules = map[string]keepRules{
	"dashboard":      {"widgets": {by: "name"}},
	"doh":            {"custom_servers": {by: "server_name"}},
	"ether_lighting": {"network_overrides": {by: "key"}, "speed_overrides": {by: "key"}},
	"global_switch":  {"acl_l3_isolation": {by: "source_network"}},
	"igmp_snooping":  {"querier_addresses": {by: "network_id mac"}},
	"ips":            {"honeypot": {by: "network_id version"}},
	"ips_suppression": {
		"alerts":          {by: "gid id"},
		"alerts.tracking": {by: "direction mode value"},
		"whitelist":       {by: "direction mode value"},
	},
	"mdns": {"custom_services": {by: "name"}, "predefined_services": {by: "code"}},
	// The controller assigns a key its date and fingerprint.
	"mgmt": {"x_ssh_keys": {by: "name type key", besides: "date fingerprint"}},
	"radio_ai": {
		"channels_blacklist":   {by: "radio channel channel_width"},
		"radios_configuration": {by: "radio"},
	},
}

// patchSetting writes a section and returns what the controller then holds.
func patchSetting[S any, PS interface {
	*S
	settings.Setting
}](ctx context.Context, client *ui.ApiClient, site string, p settings.Patch) (*S, error) {
	body, err := wireMembers(p)
	if err != nil {
		return nil, err
	}
	rules := settingRules[p.SettingKey()]
	if typ := reflect.TypeOf(p).Elem(); rules.need(typ, body) {
		stored, err := storedSetting(ctx, client, site, p.SettingKey())
		var notFound *ui.NotFoundError
		if err != nil && !errors.As(err, &notFound) {
			return nil, err
		}
		if err := rules.keep(typ, body, stored); err != nil {
			return nil, err
		}
		p = encodedPatch{p.SettingKey(), body}
	}
	out := new(S)
	if err := client.PatchSetting(ctx, site, p, PS(out)); err != nil {
		return nil, err
	}
	return out, nil
}

// storedSetting is one section as the controller holds it, every member included.
func storedSetting(ctx context.Context, client *ui.ApiClient, site, key string) (jsonObject, error) {
	var answer struct {
		Data []json.RawMessage `json:"data"`
	}
	path := "api/s/" + url.PathEscape(site) + "/get/setting/" + url.PathEscape(key)
	if err := client.Do(ctx, http.MethodGet, path, nil, &answer); err != nil {
		return nil, err
	}
	return pick(answer.Data, func(section jsonObject) bool { return section["key"] == key })
}

// wireMembers is v as the members of a JSON object.
func wireMembers(v any) (jsonObject, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var members jsonObject
	err = decoder.Decode(&members)
	return members, err
}

// need reports that body replaces an object or a list with a rule. Nothing else
// can lose anything, so nothing else needs the stored object.
func (rules keepRules) need(typ reflect.Type, body jsonObject) bool {
	for name, member := range wireTypes(typ) {
		if member.Kind() != reflect.Struct {
			continue
		}
		switch value := body[name].(type) {
		case jsonObject:
			return true
		case []any:
			if len(value) > 0 && rules[name].by != "" {
				return true
			}
		}
	}
	return false
}

// keep carries the members of stored that body would lose over into it. body is
// a patch of type typ, so what it leaves out at the top stays as it is anyway.
// It refuses when it cannot tell where one belongs, as nothing is written yet.
func (rules keepRules) keep(typ reflect.Type, body, stored jsonObject) error {
	var lost []string
	for name, member := range wireTypes(typ) {
		lost = append(lost, rules.value(name, member, body[name], stored[name])...)
	}
	if len(lost) == 0 {
		return nil
	}
	slices.Sort(lost)
	return fmt.Errorf("nothing was written, as this update would lose settings in %s that this provider does not "+
		"manage: either several entries that look the same changed at once, so there is no telling which of them "+
		"each setting belongs to, or the controller shows only a mask in place of a secret. Change such entries "+
		"one apply at a time, or make this change in the controller",
		strings.Join(slices.Compact(lost), ", "))
}

// value returns the paths where something could not be carried over.
func (rules keepRules) value(at string, typ reflect.Type, sent, stored any) []string {
	if typ.Kind() != reflect.Struct {
		return nil
	}
	switch sent := sent.(type) {
	case jsonObject:
		if stored, ok := stored.(jsonObject); ok {
			return rules.object(at, typ, sent, stored)
		}
	case []any:
		if stored, ok := stored.([]any); ok && rules[at].by != "" {
			return rules.list(at, typ, sent, stored)
		}
	}
	return nil
}

func (rules keepRules) object(at string, typ reflect.Type, sent, stored jsonObject) (lost []string) {
	known := wireTypes(typ)
	for name, value := range stored {
		switch {
		case slices.Contains(strings.Fields(rules[at].fresh), name):
			if value = rules.freshest(at+"."+name, sent[name], value); masked(value) {
				lost = append(lost, at)
			} else if value != nil {
				sent[name] = value
			}
		case rules.manages(at, known, name):
			lost = append(lost, rules.value(at+"."+name, known[name], sent[name], value)...)
		case masked(value):
			lost = append(lost, at)
		default:
			sent[name] = value
		}
	}
	return lost
}

// freshest is stored, with what the controller withheld filled in from sent.
func (rules keepRules) freshest(at string, sent, stored any) any {
	if canonical(stored) == "" {
		return sent
	}
	held, ok := stored.([]any)
	if !ok {
		if masked(stored) && sent != nil {
			return sent
		}
		return stored
	}
	known, _ := sent.([]any)
	for _, element := range held {
		object, _ := element.(jsonObject)
		for _, candidate := range known {
			before, _ := candidate.(jsonObject)
			if slices.ContainsFunc(strings.Fields(rules[at].by), func(name string) bool {
				return canonical(before[name]) != canonical(object[name])
			}) {
				continue
			}
			for name, value := range before {
				if canonical(object[name]) == "" || masked(object[name]) {
					object[name] = value
				}
			}
		}
	}
	return held
}

func (rules keepRules) manages(at string, known map[string]reflect.Type, name string) bool {
	_, ok := known[name]
	return ok && !slices.Contains(strings.Fields(rules[at].besides), name)
}

// listElement is an element with what tells it from the others.
type listElement struct {
	object jsonObject
	id     string // the identity alone, "" when the element has none
	all    string // everything the provider manages
}

// list pairs each element with the stored one of the same identity. Where
// several share it, those that are otherwise the same pair up first, and then
// the one that changed with the one that is left.
func (rules keepRules) list(at string, typ reflect.Type, sent, stored []any) (lost []string) {
	groups := map[string][2][]listElement{}
	for side, list := range [][]any{sent, stored} {
		for _, e := range rules.elements(at, typ, list) {
			group := groups[e.id]
			group[side] = append(group[side], e)
			groups[e.id] = group
		}
	}
	for _, group := range groups {
		lost = append(lost, rules.group(at, typ, group[0], group[1])...)
	}
	return lost
}

func (rules keepRules) group(at string, typ reflect.Type, now, was []listElement) (lost []string) {
	same := func(all string) func(listElement) bool {
		return func(e listElement) bool { return e.all == all }
	}
	var changed []listElement
	for _, e := range now {
		i := slices.IndexFunc(was, same(e.all))
		if i < 0 {
			changed = append(changed, e)
			continue
		}
		twins := slices.DeleteFunc(slices.Clone(was), func(o listElement) bool { return o.all != e.all })
		if len(twins) > len(slices.DeleteFunc(slices.Clone(now), func(o listElement) bool { return o.all != e.all })) &&
			!rules.alike(at, typ, twins) {
			return []string{at} // one of them left, and which one matters
		}
		lost = append(lost, rules.object(at, typ, e.object, was[i].object)...)
		was = slices.Delete(slices.Clone(was), i, i+1)
	}
	switch {
	case len(changed) == 0 || !slices.ContainsFunc(was, func(e listElement) bool {
		return rules.unmanaged(at, typ, e.object) != nil
	}):
		return lost
	case len(changed) > len(was) || !rules.alike(at, typ, was):
		return append(lost, at)
	}
	for i, e := range changed {
		lost = append(lost, rules.object(at, typ, e.object, was[i].object)...)
	}
	return lost
}

// alike reports that it does not matter which of the elements is which.
func (rules keepRules) alike(at string, typ reflect.Type, elements []listElement) bool {
	return !slices.ContainsFunc(elements, func(e listElement) bool {
		return !reflect.DeepEqual(
			rules.unmanaged(at, typ, e.object), rules.unmanaged(at, typ, elements[0].object))
	})
}

func (rules keepRules) elements(at string, typ reflect.Type, list []any) []listElement {
	out := make([]listElement, len(list))
	for i, element := range list {
		object, _ := element.(jsonObject)
		managed, _ := rules.managed(at, typ, object).(jsonObject)
		id := jsonObject{}
		for _, name := range strings.Fields(rules[at].by) {
			if value, ok := managed[name]; ok {
				id[name] = value
			}
		}
		out[i] = listElement{object: object, all: canonical(managed), id: canonical(id)}
	}
	return out
}

// managed is value without what the provider does not manage or finds empty.
func (rules keepRules) managed(at string, typ reflect.Type, value any) any {
	switch value := value.(type) {
	case jsonObject:
		known, out := wireTypes(typ), jsonObject{}
		for name, member := range value {
			if rules.manages(at, known, name) {
				if member = rules.managed(at+"."+name, known[name], member); canonical(member) != "" {
					out[name] = member
				}
			}
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, element := range value {
			out[i] = rules.managed(at, typ, element)
		}
		return out
	case nil:
		return nil
	}
	return canonical(value)
}

// unmanaged is what the provider does not manage in value, at any depth.
func (rules keepRules) unmanaged(at string, typ reflect.Type, value any) any {
	switch value := value.(type) {
	case jsonObject:
		known, out := wireTypes(typ), jsonObject{}
		for name, member := range value {
			if rules.manages(at, known, name) {
				member = rules.unmanaged(at+"."+name, known[name], member)
			}
			if member != nil {
				out[name] = member
			}
		}
		if len(out) > 0 {
			return out
		}
	case []any:
		if rules[at].by == "" {
			return nil // replaced as it is sent
		}
		out := make([]any, len(value))
		for i, element := range value {
			out[i] = rules.unmanaged(at, typ, element)
		}
		if slices.ContainsFunc(out, func(element any) bool { return element != nil }) {
			return out
		}
	}
	return nil
}

// canonical spells a value the same way whichever form it is stored in: a
// controller leaves out an empty one and may quote a number.
func canonical(value any) string {
	text := fmt.Sprint(value)
	switch value := value.(type) {
	case nil:
		return ""
	case jsonObject, []any:
		encoded, _ := json.Marshal(value)
		text = string(encoded)
	}
	if slices.Contains([]string{"0", "false", "{}", "[]"}, text) {
		return ""
	}
	return text
}

// masked reports a value that is or holds a stand-in for a secret.
func masked(value any) bool {
	switch value := value.(type) {
	case string:
		return value != "" && strings.Trim(value, "*") == ""
	case []any:
		return slices.ContainsFunc(value, masked)
	case jsonObject:
		return slices.ContainsFunc(slices.Collect(maps.Values(value)), masked)
	}
	return false
}

// wireTypes maps the wire names of a struct to the type of their value, or of
// their element for a list. Pointers and patch members are seen through.
func wireTypes(typ reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for _, field := range reflect.VisibleFields(typ) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		out[name] = valueType(field.Type)
	}
	return out
}

func valueType(typ reflect.Type) reflect.Type {
	for {
		if get, ok := typ.MethodByName("Get"); ok && get.Type.NumOut() == 2 && typ.Kind() == reflect.Struct {
			typ = get.Type.Out(0)
			continue
		}
		if typ.Kind() != reflect.Pointer && typ.Kind() != reflect.Slice {
			return typ
		}
		typ = typ.Elem()
	}
}
