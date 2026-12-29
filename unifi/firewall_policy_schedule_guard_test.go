package unifi

import (
	"context"
	"errors"
	"testing"

	ui "oddparts.dev/go-unifi/unifi"
)

// A rule scheduled in the UI must not start to run permanently because an
// apply changed something else, and the controller refuses a policy without a
// schedule.
func TestFirewallPolicyFillSchedule(t *testing.T) {
	hours := &ui.FirewallPolicySchedule{Mode: new("EVERY_DAY")}
	declared := ui.Set(ui.FirewallPolicySchedulePatch{Mode: ui.Set("EVERY_WEEK")})
	for name, tc := range map[string]struct {
		id       string
		declared ui.Opt[ui.FirewallPolicySchedulePatch]
		stored   *ui.FirewallPolicy
		err      error
		want     string
	}{
		"create":                       {want: "ALWAYS"},
		"declared":                     {id: "p1", declared: declared, stored: &ui.FirewallPolicy{}, want: "EVERY_WEEK"},
		"update of a scheduled policy": {id: "p1", stored: &ui.FirewallPolicy{Schedule: hours}},
		"update of one without":        {id: "p1", stored: &ui.FirewallPolicy{}, want: "ALWAYS"},
		"failed read":                  {id: "p1", err: errors.New("unreachable")},
	} {
		p := ui.FirewallPolicyPatch{Schedule: tc.declared}
		read := func(context.Context, string, string) (*ui.FirewallPolicy, error) { return tc.stored, tc.err }
		firewallPolicyFillSchedule(t.Context(), read, "default", tc.id, &p)
		schedule, _ := p.Schedule.Get()
		if mode, _ := schedule.Mode.Get(); mode != tc.want {
			t.Errorf("%s: writes mode %q, want %q", name, mode, tc.want)
		}
	}
}
