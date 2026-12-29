package unifi

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	ui "oddparts.dev/go-unifi/unifi"
)

// The controller keys its NAT duplicate check on rule_index alone and counts
// a missing index as a value, so on a site that already holds an index-less
// rule every create that omits rule_index is refused ("duplicate
// rule_index"). It never assigns an index itself, before or after the
// create, and never renumbers on delete. A create the practitioner left
// unset therefore has to carry an index the provider chose.

// natIndexPolicy is what choosing a rule_index needs to know about one
// controller release.
type natIndexPolicy struct {
	// min and max bound the indexes the controller accepts, inclusive.
	min, max int64
	// unsetOccupies is the index a rule stored without one collides with,
	// or nil when it collides with no explicit index.
	unsetOccupies *int64
}

// natRecordedIndexPolicy is the one place the provider learns a release's
// rule_index range and how an index-less rule counts against it, from what
// go-unifi measured on that release.
func natRecordedIndexPolicy(version string) (natIndexPolicy, bool) {
	return natIndexPolicyFrom(ui.BehaviorFor(version))
}

// natIndexPolicyFrom chooses only when the release records both that the
// controller never assigns rule_index and the range it accepts. Otherwise a
// create without rule_index goes out without one. No release records an
// explicit index that an index-less rule collides with, so unsetOccupies
// stays nil.
func natIndexPolicyFrom(behavior ui.ReleaseBehavior) (natIndexPolicy, bool) {
	if !slices.Contains(behavior.NeverAssigned["Nat"], "rule_index") {
		return natIndexPolicy{}, false
	}
	span, ok := behavior.FieldRanges["Nat"]["rule_index"]
	if !ok {
		return natIndexPolicy{}, false
	}
	return natIndexPolicy{min: span.Min, max: span.Max}, true
}

// natLowestFreeIndex is the smallest index in the policy's range that no
// existing rule holds.
func natLowestFreeIndex(policy natIndexPolicy, rules []ui.Nat) (int64, error) {
	if policy.min > policy.max {
		return 0, fmt.Errorf("rule_index range %d..%d is empty", policy.min, policy.max)
	}
	taken := make(map[int64]struct{}, len(rules))
	for _, rule := range rules {
		switch {
		case rule.RuleIndex != nil:
			taken[*rule.RuleIndex] = struct{}{}
		case policy.unsetOccupies != nil:
			taken[*policy.unsetOccupies] = struct{}{}
		}
	}
	// Counted rather than ranged to max, so a max of math.MaxInt64 cannot
	// overflow the loop variable.
	for index := policy.min; ; index++ {
		if _, ok := taken[index]; !ok {
			return index, nil
		}
		if index == policy.max {
			return 0, fmt.Errorf(
				"every rule_index from %d to %d is in use on this site", policy.min, policy.max)
		}
	}
}

// siteLocks hands out one mutex per site. The zero value is ready to use.
type siteLocks struct {
	mu    sync.Mutex
	sites map[string]*sync.Mutex
}

// lock blocks until site's mutex is held and returns its release.
func (l *siteLocks) lock(site string) func() {
	l.mu.Lock()
	if l.sites == nil {
		l.sites = make(map[string]*sync.Mutex)
	}
	m, ok := l.sites[site]
	if !ok {
		m = &sync.Mutex{}
		l.sites[site] = m
	}
	l.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// natAllocatingCreate wraps the NAT create so a rule sent without rule_index
// gets the lowest free one. Terraform creates resources in parallel, so the
// list, the choice and the create run under the site's lock until the
// create answers; otherwise two creates could read the same free index.
// User-set creates take the lock too, so the list always sees them. Rules
// already on the controller are only read, never rewritten.
func natAllocatingCreate(
	create func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error),
	list func(ctx context.Context, site string) ([]ui.Nat, error),
	policy func() (natIndexPolicy, bool),
	locks *siteLocks,
) func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
	return func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
		recorded, ok := policy()
		if !ok {
			return create(ctx, site, in)
		}
		unlock := locks.lock(site)
		defer unlock()
		if in.RuleIndex != nil {
			return create(ctx, site, in)
		}
		rules, err := list(ctx, site)
		if err != nil {
			return nil, fmt.Errorf("listing NAT rules to choose a rule_index: %w", err)
		}
		index, err := natLowestFreeIndex(recorded, rules)
		if err != nil {
			return nil, err
		}
		chosen := *in
		chosen.RuleIndex = &index
		return create(ctx, site, &chosen)
	}
}

// natDuplicateIndexError turns the controller's duplicate refusal, which
// names neither the index nor the fix, into one that does. Any other error
// passes through unchanged. The controller's own text stays wrapped at the
// end, so DiagErrorText still drops a request payload after it.
func natDuplicateIndexError(err error, site string, sent *int64) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	if !strings.Contains(text, "NatRuleInvalidParameters") ||
		!strings.Contains(text, "duplicate rule_index") {
		return err
	}
	const advice = "Set rule_index to a value no other NAT rule on the site uses."
	if sent == nil {
		return fmt.Errorf(
			"the controller refused this NAT rule as a duplicate rule_index: it was sent "+
				"without one, and the controller counts a missing rule_index as a value, so "+
				"another NAT rule on site %q without one collides with it. %s The controller answered: %w",
			site, advice, err)
	}
	return fmt.Errorf(
		"the controller refused rule_index %d as a duplicate: another NAT rule on site %q "+
			"already uses it. %s The controller answered: %w",
		*sent, site, advice, err)
}
