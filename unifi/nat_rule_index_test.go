package unifi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// The policies here are synthetic. The real range and unset rule are
// natRecordedIndexPolicy's to report, and these tests must not depend on
// what any release turns out to record.

func natIndex(i int64) *int64 { return &i }

func natRules(indexes ...*int64) []ui.Nat {
	rules := make([]ui.Nat, len(indexes))
	for i, index := range indexes {
		rules[i] = ui.Nat{ID: fmt.Sprintf("existing-%d", i), RuleIndex: index}
	}
	return rules
}

func TestNatLowestFreeIndex(t *testing.T) {
	plain := natIndexPolicy{min: 10, max: 20}
	unsetIsTen := natIndexPolicy{min: 10, max: 20, unsetOccupies: natIndex(10)}

	tests := []struct {
		name   string
		policy natIndexPolicy
		rules  []ui.Nat
		want   int64
	}{
		{"empty site gets the minimum", plain, nil, 10},
		{"first gap", plain, natRules(natIndex(10), natIndex(11), natIndex(13), natIndex(15)), 12},
		{"order of the list does not matter", plain, natRules(natIndex(12), natIndex(10), natIndex(11)), 13},
		{"indexes outside the range are ignored", plain, natRules(natIndex(3), natIndex(99)), 10},
		{"index-less rule occupies what the policy says", unsetIsTen, natRules(nil), 11},
		{"index-less rule plus explicit ones", unsetIsTen, natRules(nil, natIndex(11)), 12},
		{"index-less rule occupies nothing when the policy says so", plain, natRules(nil), 10},
		{"no index-less rule, nothing extra occupied", unsetIsTen, natRules(natIndex(12)), 10},
		{"last free slot is max", natIndexPolicy{min: 0, max: 2}, natRules(natIndex(0), natIndex(1)), 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := natLowestFreeIndex(tt.policy, tt.rules)
			if err != nil {
				t.Fatalf("natLowestFreeIndex: %v", err)
			}
			if got != tt.want {
				t.Fatalf("natLowestFreeIndex = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestNatLowestFreeIndexRefusesWhenNothingIsFree(t *testing.T) {
	full := natIndexPolicy{min: 0, max: 1, unsetOccupies: natIndex(1)}
	if got, err := natLowestFreeIndex(full, natRules(natIndex(0), nil)); err == nil {
		t.Fatalf("natLowestFreeIndex = %d on a full range, want an error", got)
	}
	if got, err := natLowestFreeIndex(natIndexPolicy{min: 5, max: 4}, nil); err == nil {
		t.Fatalf("natLowestFreeIndex = %d on an empty range, want an error", got)
	}
}

// fakeNatController stands in for one controller across sites, applying the
// measured duplicate rule: two rules on a site collide when their indexes
// are equal, when both have none, or when one has none and the other holds
// the index an index-less rule occupies.
type fakeNatController struct {
	policy natIndexPolicy
	// latency is how long a create takes before it is stored, which is the
	// window a racing create would slip through.
	latency time.Duration

	mu    sync.Mutex
	sites map[string][]ui.Nat
	lists int
}

func (f *fakeNatController) collides(a, b *int64) bool {
	switch {
	case a != nil && b != nil:
		return *a == *b
	case a == nil && b == nil:
		return true
	case f.policy.unsetOccupies == nil:
		return false
	case a == nil:
		return *b == *f.policy.unsetOccupies
	default:
		return *a == *f.policy.unsetOccupies
	}
}

func (f *fakeNatController) list(_ context.Context, site string) ([]ui.Nat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	return append([]ui.Nat(nil), f.sites[site]...), nil
}

func (f *fakeNatController) create(_ context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
	time.Sleep(f.latency)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.sites[site] {
		if f.collides(existing.RuleIndex, in.RuleIndex) {
			return nil, errors.New("api.err.NatRuleInvalidParameters: duplicate rule_index")
		}
	}
	if f.sites == nil {
		f.sites = make(map[string][]ui.Nat)
	}
	created := *in
	created.ID = fmt.Sprintf("%s-%d", site, len(f.sites[site]))
	f.sites[site] = append(f.sites[site], created)
	return &created, nil
}

func (f *fakeNatController) allocating(locks *siteLocks) func(context.Context, string, *ui.Nat) (*ui.Nat, error) {
	return natAllocatingCreate(f.create, f.list,
		func() (natIndexPolicy, bool) { return f.policy, true }, locks)
}

func TestNatAllocatingCreateChoosesLowestFree(t *testing.T) {
	controller := &fakeNatController{
		policy: natIndexPolicy{min: 0, max: 99, unsetOccupies: natIndex(0)},
		sites:  map[string][]ui.Nat{"default": natRules(nil, natIndex(1))},
	}
	created, err := controller.allocating(&siteLocks{})(context.Background(), "default", &ui.Nat{})
	if err != nil {
		t.Fatalf("create next to an index-less rule: %v", err)
	}
	if created.RuleIndex == nil || *created.RuleIndex != 2 {
		t.Fatalf("rule_index = %v, want 2", created.RuleIndex)
	}
	if len(controller.sites["default"]) != 3 || controller.sites["default"][0].RuleIndex != nil {
		t.Fatalf("existing rules changed: %+v", controller.sites["default"])
	}
}

func TestNatAllocatingCreateSendsUserIndexUnchanged(t *testing.T) {
	for _, want := range []int64{0, 7} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			controller := &fakeNatController{
				policy: natIndexPolicy{min: 0, max: 99},
				sites:  map[string][]ui.Nat{"default": natRules(natIndex(1))},
			}
			created, err := controller.allocating(&siteLocks{})(
				context.Background(), "default", &ui.Nat{RuleIndex: natIndex(want)})
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			if created.RuleIndex == nil || *created.RuleIndex != want {
				t.Fatalf("rule_index = %v, want %d", created.RuleIndex, want)
			}
			if controller.lists != 0 {
				t.Fatalf("listed %d times for a user-set index, want 0", controller.lists)
			}
		})
	}
}

// Every release the SDK serves records the range and that rule_index is
// never assigned, so each one allocates, over exactly the recorded range.
func TestNatRecordedIndexPolicyReadsEveryRelease(t *testing.T) {
	for _, release := range ui.BehaviorByRelease {
		t.Run(release.Release, func(t *testing.T) {
			policy, ok := natRecordedIndexPolicy(release.Release)
			if !ok {
				t.Fatal("no policy for a release that records rule_index's range")
			}
			span := release.FieldRanges["Nat"]["rule_index"]
			if policy.min != span.Min || policy.max != span.Max {
				t.Fatalf("range %d..%d, want %d..%d", policy.min, policy.max, span.Min, span.Max)
			}
			if policy.unsetOccupies != nil {
				t.Fatalf("unsetOccupies = %d, want nil: no release records one", *policy.unsetOccupies)
			}
		})
	}
}

func TestNatIndexPolicyFromNeedsBothFacts(t *testing.T) {
	ranged := map[string]map[string]ui.IntRange{"Nat": {"rule_index": {Min: 5, Max: 9}}}
	never := map[string][]string{"Nat": {"rule_index"}}
	tests := []struct {
		name     string
		behavior ui.ReleaseBehavior
		want     bool
	}{
		{"both", ui.ReleaseBehavior{FieldRanges: ranged, NeverAssigned: never}, true},
		{"range only", ui.ReleaseBehavior{FieldRanges: ranged}, false},
		{"never assigned only", ui.ReleaseBehavior{NeverAssigned: never}, false},
		{"neither", ui.ReleaseBehavior{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy, ok := natIndexPolicyFrom(tt.behavior)
			if ok != tt.want {
				t.Fatalf("ok = %t, want %t", ok, tt.want)
			}
			if ok && (policy.min != 5 || policy.max != 9) {
				t.Fatalf("range %d..%d, want 5..9", policy.min, policy.max)
			}
		})
	}
}

// A migrated Network 11 site holds an index-less rule. A create without
// rule_index there gets the lowest index instead of colliding with it.
func TestNatAllocatingCreateBesideIndexLessRuleOnNetwork11(t *testing.T) {
	policy, ok := natRecordedIndexPolicy("11.0.104")
	if !ok {
		t.Fatal("no policy recorded for 11.0.104")
	}
	controller := &fakeNatController{
		policy: policy,
		sites:  map[string][]ui.Nat{"default": natRules(nil, natIndex(1))},
	}
	created, err := controller.allocating(&siteLocks{})(context.Background(), "default", &ui.Nat{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.RuleIndex == nil || *created.RuleIndex != policy.min {
		t.Fatalf("rule_index = %v, want %d", created.RuleIndex, policy.min)
	}
}

// Without a recorded policy the create is exactly what it was before
// allocation existed: no list, and rule_index stays unset.
func TestNatAllocatingCreateLeavesIndexUnsetWithoutRecordedPolicy(t *testing.T) {
	controller := &fakeNatController{}
	create := natAllocatingCreate(controller.create, controller.list,
		func() (natIndexPolicy, bool) { return natIndexPolicyFrom(ui.ReleaseBehavior{}) }, &siteLocks{})
	created, err := create(context.Background(), "default", &ui.Nat{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.RuleIndex != nil {
		t.Fatalf("rule_index = %d, want unset", *created.RuleIndex)
	}
	if controller.lists != 0 {
		t.Fatalf("listed %d times without a policy, want 0", controller.lists)
	}
}

func TestNatAllocatingCreateParallelCreatesGetDistinctIndexes(t *testing.T) {
	const workers = 10
	controller := &fakeNatController{
		policy:  natIndexPolicy{min: 0, max: 99, unsetOccupies: natIndex(0)},
		latency: 2 * time.Millisecond,
		sites:   map[string][]ui.Nat{"default": natRules(nil)},
	}
	create := controller.allocating(&siteLocks{})

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan *ui.Nat, workers)
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			<-start
			created, err := create(context.Background(), "default", &ui.Nat{})
			if err != nil {
				errs <- err
				return
			}
			results <- created
		})
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Errorf("parallel create: %v", err)
	}
	seen := make(map[int64]bool)
	for created := range results {
		if created.RuleIndex == nil {
			t.Fatal("a parallel create went out without rule_index")
		}
		if seen[*created.RuleIndex] {
			t.Fatalf("rule_index %d chosen twice", *created.RuleIndex)
		}
		seen[*created.RuleIndex] = true
	}
	if len(seen) != workers {
		t.Fatalf("%d distinct indexes, want %d", len(seen), workers)
	}
}

// A create held open on one site must not stop another site's create.
func TestNatAllocatingCreateSitesDoNotBlockEachOther(t *testing.T) {
	controller := &fakeNatController{policy: natIndexPolicy{min: 0, max: 99}}
	entered := make(chan struct{})
	release := make(chan struct{})
	slow := func(ctx context.Context, site string, in *ui.Nat) (*ui.Nat, error) {
		if site == "held" {
			close(entered)
			<-release
		}
		return controller.create(ctx, site, in)
	}
	create := natAllocatingCreate(slow, controller.list,
		func() (natIndexPolicy, bool) { return controller.policy, true }, &siteLocks{})

	heldDone := make(chan error, 1)
	go func() {
		_, err := create(context.Background(), "held", &ui.Nat{})
		heldDone <- err
	}()
	<-entered

	otherDone := make(chan error, 1)
	go func() {
		_, err := create(context.Background(), "other", &ui.Nat{})
		otherDone <- err
	}()
	select {
	case err := <-otherDone:
		if err != nil {
			t.Errorf("create on the other site: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("create on one site waited for a create on another")
	}
	close(release)
	if err := <-heldDone; err != nil {
		t.Fatalf("create on the held site: %v", err)
	}
}

// rule_index is Optional+Computed, so an unset one is Unknown at create. It
// must be sent as nothing, so the allocator can tell it from an explicit 0.
func TestNatRuleIndexFieldWritesWhatWasSet(t *testing.T) {
	var field resourcekit.Field[natKitModel, ui.Nat]
	for _, f := range natKitSpec().Fields {
		if f.WireName() == "rule_index" {
			field = f
		}
	}
	if field == nil {
		t.Fatal("natKitSpec has no rule_index field")
	}

	tests := []struct {
		name  string
		value types.Int64
		want  *int64
	}{
		{"unknown is not sent", types.Int64Unknown(), nil},
		{"null is not sent", types.Int64Null(), nil},
		{"explicit zero is sent", types.Int64Value(0), natIndex(0)},
		{"explicit index is sent", types.Int64Value(42), natIndex(42)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sdk ui.Nat
			if diags := field.ToSDK(context.Background(), &natKitModel{RuleIndex: tt.value}, &sdk); diags.HasError() {
				t.Fatalf("ToSDK: %v", diags)
			}
			got := sdk.RuleIndex
			switch {
			case tt.want == nil && got != nil:
				t.Fatalf("rule_index sent as %d, want unset", *got)
			case tt.want != nil && (got == nil || *got != *tt.want):
				t.Fatalf("rule_index sent as %v, want %d", got, *tt.want)
			}
		})
	}
}
