package providercompiler

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"oddparts.dev/go-unifi/meta"
)

// reasonBelongsUISends replaces reasonBelongsUnmeasured where the
// controller's own UI sends the field on the surface's branch: go-unifi's
// ui_sends_when says it belongs to that kind of object, so the omission is
// the provider's gap, not a field foreign to the surface. Branches names the
// UI conditions that matched.
const reasonBelongsUISends = "belongs: ui_sends_when"

// parseBranchKey reads a behaviour branch key ("purpose=vpn-client,vpn_type=wireguard-client")
// into its wire=value pairs.
func parseBranchKey(key string) (map[string]string, error) {
	pairs := map[string]string{}
	for pair := range strings.SplitSeq(key, ",") {
		wire, value, found := strings.Cut(pair, "=")
		if !found || wire == "" || value == "" {
			return nil, fmt.Errorf("branch key %q has a part that is not \"wire=value\"", key)
		}
		pairs[wire] = value
	}
	return pairs, nil
}

// branchKey renders pairs the way the behaviour artifact keys a branch:
// sorted by wire and comma-separated.
func branchKey(pairs map[string]string) string {
	parts := make([]string, 0, len(pairs))
	for _, wire := range slices.Sorted(maps.Keys(pairs)) {
		parts = append(parts, wire+"="+pairs[wire])
	}
	return strings.Join(parts, ",")
}

// pairsWithin reports whether every pair of inner holds in outer.
func pairsWithin(inner, outer map[string]string) bool {
	for wire, value := range inner {
		if outer[wire] != value {
			return false
		}
	}
	return true
}

// checkSurfaceBranch refuses a policy branch the SDK's facts cannot place:
// one that names a wire the lead struct does not carry, or that no measured
// branch of the lead struct extends on some serving release. A branch that
// matched nothing would leave every fact keyed by branch silently unread.
func checkSurfaceBranch(branch map[string]string, source projection, releases []behaviorRelease) error {
	if len(branch) == 0 {
		return nil
	}
	for _, wire := range slices.Sorted(maps.Keys(branch)) {
		if branch[wire] == "" {
			return fmt.Errorf("policy branch gives %q no value", wire)
		}
		if _, observed := structuralMemberField(source.Lead.Fields, wire); !observed {
			return fmt.Errorf("policy branch names %q, which %s does not carry", wire, source.Lead.GoType)
		}
	}
	for _, release := range servingReleases(releases, source) {
		keys, err := surfaceBranchKeys(release.facts, source.Lead.Name, branch)
		if err != nil {
			return err
		}
		if len(keys) == 1 {
			return fmt.Errorf("policy branch %s matches no branch go-unifi measured for %s on %s",
				branchKey(branch), source.Lead.GoType, release.release)
		}
	}
	return nil
}

// surfaceBranchKeys is the surface's branch followed by every measured branch
// of key that extends it: the kinds of object the surface can hold. A surface
// fixing purpose and vpn_type still spans each wireguard_client_mode.
func surfaceBranchKeys(facts behaviorFacts, key string, branch map[string]string) ([]map[string]string, error) {
	keys := []map[string]string{branch}
	for _, measured := range facts.Writes[key].Branches {
		pairs, err := parseBranchKey(measured)
		if err != nil {
			return nil, fmt.Errorf("behaviour artifact: %s: %w", key, err)
		}
		if pairsWithin(branch, pairs) {
			keys = append(keys, pairs)
		}
	}
	return keys, nil
}

// uiSendsOn returns the UI conditions under which the controller's UI sends
// path on one of the surface's branches, rendered as branch keys. A
// condition matches when all its pairs hold on some branch the surface spans.
func uiSendsOn(facts behaviorFacts, key string, branch map[string]string, path string) ([]string, error) {
	conditions := facts.UISendsWhen[key][path]
	if len(conditions) == 0 || len(branch) == 0 {
		return nil, nil
	}
	keys, err := surfaceBranchKeys(facts, key, branch)
	if err != nil {
		return nil, err
	}
	var matched []string
	for _, condition := range conditions {
		for _, pairs := range keys {
			if pairsWithin(condition, pairs) {
				if rendered := branchKey(condition); !slices.Contains(matched, rendered) {
					matched = append(matched, rendered)
				}
				break
			}
		}
	}
	sort.Strings(matched)
	return matched, nil
}

// belongsByUI gives the reason row for a lead-struct field the UI sends on
// the surface's branch on any serving release, naming the releases when not
// all of them agree. ok is false when no release lists it: the fact is
// positive only, so that is no evidence either way.
func belongsByUI(owner meta.ResourceMeta, branch map[string]string, path string, releases []behaviorRelease) (omittedMapping, bool, error) {
	serving := servingOwnerReleases(owner, releases)
	var holdsOn, conditions []string
	for _, release := range serving {
		matched, err := uiSendsOn(release.facts, owner.Name, branch, path)
		if err != nil {
			return omittedMapping{}, false, err
		}
		if len(matched) == 0 {
			continue
		}
		holdsOn = append(holdsOn, release.release)
		for _, condition := range matched {
			if !slices.Contains(conditions, condition) {
				conditions = append(conditions, condition)
			}
		}
	}
	if len(holdsOn) == 0 {
		return omittedMapping{}, false, nil
	}
	sort.Strings(conditions)
	row := omittedMapping{Reason: reasonBelongsUISends, Branches: conditions}
	if len(holdsOn) < len(serving) {
		row.Releases = holdsOn
	}
	return row, true, nil
}

// belongingNotices names each omitted field the UI says belongs to the
// surface, so the gap shows on every compile rather than only in the report.
func belongingNotices(surface string, rows []omittedMapping) []string {
	var notices []string
	for _, row := range rows {
		if row.Reason == reasonBelongsUISends {
			notices = append(notices, fmt.Sprintf(
				"%s omits %q, which the controller's UI sends on %s (ui_sends_when)",
				surface, row.StructuralName, strings.Join(row.Branches, " or ")))
		}
	}
	return notices
}
