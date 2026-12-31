package unifi

import (
	"net/http"
	"testing"
)

func scheduleTaskTargets(macs ...string) []any {
	out := []any{}
	for _, mac := range macs {
		out = append(out, map[string]any{"mac": mac})
	}
	return out
}

func scheduleTaskBase() map[string]any {
	return map[string]any{
		"name": "nightly-upgrade", "cron_expr": "0 3 * * *", "execute_only_once": true,
		"upgrade_targets": scheduleTaskTargets("00:00:5e:00:53:01"),
	}
}

func scheduleTaskZero() map[string]any {
	return merged(scheduleTaskBase(), map[string]any{
		"name": "", "cron_expr": "", "execute_only_once": false, "upgrade_targets": []any{},
	})
}

func scheduleTaskTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_schedule_task", collection: "scheduletask",
		base: scheduleTaskBase(), full: merged(scheduleTaskBase(), map[string]any{"action": "upgrade"}),
		change: map[string]any{"cron_expr": "0 4 * * *"}, wire: "cron_expr", stored: "0 5 * * *",
	}
}

func TestScheduleTaskWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "scheduletask"))
	r := newWireResource(t, c.url, "unifi_schedule_task")
	with := func(extra map[string]any) map[string]any { return merged(scheduleTaskBase(), extra) }
	two := scheduleTaskTargets("00:00:5e:00:53:01", "00:00:5e:00:53:02")
	requireWire(t, "schedule_task", c, r, []wireStep{
		{"create with only the required attributes", scheduleTaskBase()},
		{"change one attribute", with(map[string]any{"cron_expr": "0 4 * * *"})},
		{"set every optional attribute", with(map[string]any{"action": "upgrade"})},
		{"add a target", with(map[string]any{"upgrade_targets": two})},
		{"change a target", with(map[string]any{
			"upgrade_targets": scheduleTaskTargets("00:00:5e:00:53:01", "00:00:5e:00:53:03"),
		})},
		{"remove a target", with(map[string]any{"upgrade_targets": scheduleTaskTargets("00:00:5e:00:53:03")})},
		{"every empty, false and empty list", scheduleTaskZero()},
	})
}

func TestScheduleTaskWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "scheduletask"))
	r := newWireResource(t, c.url, "unifi_schedule_task")
	full := merged(scheduleTaskBase(), map[string]any{"action": "upgrade", "site": "branch"})
	requireWire(t, "schedule_task_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"execute_only_once": false})},
	})
}

func TestScheduleTaskWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "scheduletask"))
	r := newWireResource(t, c.url, "unifi_schedule_task")
	requireWire(t, "schedule_task_zero", c, r, []wireStep{
		{"create with every empty, false and empty list", scheduleTaskZero()},
	})
}

func TestScheduleTaskTraps(t *testing.T) {
	trap := scheduleTaskTrap()
	trap.run(t)

	t.Run("zeros the controller does not report", func(t *testing.T) {
		trap.requireZerosUnreported(t, scheduleTaskZero())
	})

	t.Run("a removed action", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})
}

// The controller refuses an update that leaves out one of these, changed or not.
func TestUpdateSendsWhatTheControllerRequires(t *testing.T) {
	for wire, tc := range map[string]struct {
		typeName, collection string
		config               map[string]any
	}{
		"type":      {"unifi_dhcp_option", "dhcpoption", dhcpOptionBase()},
		"cron_expr": {"unifi_schedule_task", "scheduletask", scheduleTaskBase()},
	} {
		t.Run(tc.typeName, func(t *testing.T) {
			col := restCollection("default", tc.collection)
			col.refuse = func(method string, body map[string]any) string {
				if method == http.MethodPut && body[wire] == nil {
					return "api.err.Invalid"
				}
				return ""
			}
			r := newWireResource(t, newWireController(t, col).url, tc.typeName)
			r.apply(t, tc.config)
			r.apply(t, merged(tc.config, map[string]any{"name": "renamed"}))
		})
	}
}
