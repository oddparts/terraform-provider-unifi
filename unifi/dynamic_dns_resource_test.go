package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

func TestAccDynamicDNS_dyndns(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDynamicDNSConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_dynamic_dns.test", "service", "dyndns"),
					resource.TestCheckResourceAttr(
						"unifi_dynamic_dns.test",
						"host_name",
						"test.example.com",
					),
					resource.TestCheckResourceAttr(
						"unifi_dynamic_dns.test",
						"server",
						"dyndns.example.com",
					),
				),
			},
			{
				ResourceName:    "unifi_dynamic_dns.test",
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

const testAccDynamicDNSConfig = `
resource "unifi_dynamic_dns" "test" {
	service = "dyndns"

	host_name = "test.example.com"

	server   = "dyndns.example.com"
	login    = "testuser"
	password = "password"
}
`

// TestDynamicDNSOptionalFieldsStayAbsent pins the hand mapper's null
// handling on both paths: a null optional attribute is not written to the
// SDK struct, and an empty SDK value reads back null rather than "".
func TestDynamicDNSOptionalFieldsStayAbsent(t *testing.T) {
	ctx := context.Background()
	spec := dynamicDNSKitSpec()

	model := dynamicDnsKitModel{
		HostName:  types.StringValue("test.example.com"),
		Interface: types.StringValue("wan"),
		Service:   types.StringValue("dyndns"),
		Login:     types.StringNull(),
		Password:  types.StringNull(),
		Server:    types.StringNull(),
	}
	var sdk unifi.DynamicDNS
	for _, field := range spec.Fields {
		if d := field.ToSDK(ctx, &model, &sdk); d.HasError() {
			t.Fatalf("ToSDK(%s): %v", field.WireName(), d)
		}
	}
	if util.OrZero(sdk.Login) != "" || util.OrZero(sdk.Password) != "" || util.OrZero(sdk.Server) != "" {
		t.Errorf("null optional fields reached the SDK struct: %+v", sdk)
	}

	var back dynamicDnsKitModel
	for _, field := range spec.Fields {
		if d := field.ToModel(ctx, &sdk, &back); d.HasError() {
			t.Fatalf("ToModel(%s): %v", field.WireName(), d)
		}
	}
	if !back.Login.IsNull() || !back.Password.IsNull() || !back.Server.IsNull() {
		t.Errorf("empty optional fields did not read back null: %+v", back)
	}
}

func TestAccDynamicDNSList_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccDynamicDNSConfig,
			},
			{
				Query: true,
				Config: `
					provider "unifi" {}
					list "unifi_dynamic_dns" "test" {
						provider = unifi
						config {
							filter {
								name  = "host_name"
								value = "test.example.com"
							}
						}
					}
				`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast("unifi_dynamic_dns.test", 1),
				},
			},
		},
	})
}
