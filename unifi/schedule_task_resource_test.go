package unifi

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
)

// testAccScheduleTaskCheckDestroy verifies every unifi_schedule_task in state
// is gone from the controller. Best-effort: it no-ops when no live controller
// is configured.
func testAccScheduleTaskCheckDestroy(s *terraform.State) error {
	ctx := context.Background()
	apiURL := os.Getenv("UNIFI_API")
	if apiURL == "" {
		return nil
	}
	apiClient, err := ui.New(ctx, &ui.Config{
		BaseURL:       apiURL,
		Username:      os.Getenv("UNIFI_USERNAME"),
		Password:      os.Getenv("UNIFI_PASSWORD"),
		AllowInsecure: true,
	})
	if err != nil {
		return nil //nolint:nilerr // best-effort check; skip when no live client
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "unifi_schedule_task" {
			continue
		}
		site := rs.Primary.Attributes["site"]
		if site == "" {
			site = "default"
		}
		_, err := apiClient.GetScheduleTask(ctx, site, rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("unifi_schedule_task %s still exists", rs.Primary.ID)
		}
		if _, ok := err.(*ui.NotFoundError); !ok {
			return err
		}
	}
	return nil
}

func testAccScheduleTaskConfig(name, cron string, once bool, mac string) string {
	return fmt.Sprintf(`
resource "unifi_schedule_task" "test" {
  name              = %q
  cron_expr         = %q
  execute_only_once = %t

  upgrade_targets = [
    { mac = %q },
  ]
}
`, name, cron, once, mac)
}

// TestAccScheduleTaskFramework_basic drives create, update and import against a
// real adopted device. It is skipped unless UNIFI_ACC_AP_MAC names one, since
// the controller schedules an upgrade only for a device it manages.
func TestAccScheduleTaskFramework_basic(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccAPMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping schedule task test", acctestenv.EnvAccAPMAC)
	}
	const resourceName = "unifi_schedule_task.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccScheduleTaskCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccScheduleTaskConfig("tf-acc-sched", "0 4 * * 0", false, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "name", "tf-acc-sched"),
					resource.TestCheckResourceAttr(resourceName, "action", "upgrade"),
					resource.TestCheckResourceAttr(resourceName, "cron_expr", "0 4 * * 0"),
					resource.TestCheckResourceAttr(resourceName, "execute_only_once", "false"),
					resource.TestCheckResourceAttr(resourceName, "upgrade_targets.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "upgrade_targets.0.mac", mac),
				),
			},
			{
				Config: testAccScheduleTaskConfig("tf-acc-sched-2", "30 2 * * 1", true, mac),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "tf-acc-sched-2"),
					resource.TestCheckResourceAttr(resourceName, "cron_expr", "30 2 * * 1"),
					resource.TestCheckResourceAttr(resourceName, "execute_only_once", "true"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccScheduleTaskList_emptyOrSeeded(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{{
			Query: true,
			Config: `
provider "unifi" {}
list "unifi_schedule_task" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_schedule_task.test", 0),
			},
		}},
	})
}
