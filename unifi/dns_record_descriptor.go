package unifi

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_dns_record "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dns_record"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// dnsRecordKitSpec keeps the one entry the artifacts cannot state: ttl's
// unit (the controller counts seconds).
func dnsRecordKitSpec() resourcekit.Spec[dnsRecordKitModel, ui.DNSRecord] {
	return resourcekit.Spec[dnsRecordKitModel, ui.DNSRecord]{
		TypeName: "dns_record",
		Subject:  "Dns Record",
		New:      func() *ui.DNSRecord { return &ui.DNSRecord{} },
		ID:       func(m *dnsRecordKitModel) *types.String { return &m.ID },
		Site:     func(m *dnsRecordKitModel) *types.String { return &m.Site },
		Timeouts: func(m *dnsRecordKitModel) *timeouts.Value { return &m.Timeouts },
		Fields: resourcekit.Override(dnsRecordGenFields(), []resourcekit.Field[dnsRecordKitModel, ui.DNSRecord]{
			// Computed-only: go-unifi publishes no write evidence for it.
			resourcekit.ReadOnly[dnsRecordKitModel, ui.DNSRecord](
				resourcekit.ObjectField[dnsRecordKitModel, ui.DNSRecord, ui.DNSRecordCloudTemplate]{
					Wire:      "cloud_template",
					Model:     func(m *dnsRecordKitModel) *types.Object { return &m.CloudTemplate },
					SDK:       func(s *ui.DNSRecord) **ui.DNSRecordCloudTemplate { return &s.CloudTemplate },
					AttrTypes: dnsRecordCloudTemplateAttrTypes,
					Encode: func(context.Context, types.Object) (*ui.DNSRecordCloudTemplate, diag.Diagnostics) {
						return nil, nil
					},
					Decode: func(ctx context.Context, e *ui.DNSRecordCloudTemplate) (types.Object, diag.Diagnostics) {
						return types.ObjectValueFrom(ctx, dnsRecordCloudTemplateAttrTypes,
							dnsRecordCloudTemplateModel(cloudTemplateModelOf(cloudTemplateValues(*e))))
					},
					Elide: resourcekit.KeepZero,
				}),
			resourcekit.Patched(
				resourcekit.DurationPtrField[dnsRecordKitModel, ui.DNSRecord]{
					Wire:  "ttl",
					Model: func(m *dnsRecordKitModel) *timetypes.GoDuration { return &m.TTL },
					SDK:   func(s *ui.DNSRecord) **int64 { return &s.Ttl },
					Units: time.Second,
					Elide: resourcekit.NullZero,
				}, func(p *ui.DNSRecordPatch) *ui.Opt[int64] { return &p.Ttl }, resourcekit.ClearDelete),
		}),
		Patch: dnsRecordPatchBackend(nil),
	}
}

// dnsRecordKitSchema is the schema half: the generated schema, the version its
// state migration established, and the upgrader itself.
func dnsRecordKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource: resource_dns_record.DnsRecordResourceSchema,
		// v1: ttl moved from Int64 seconds to a GoDuration string.
		Version:  1,
		Timeouts: timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Upgraders: func(_ context.Context, built schema.Schema) map[int64]resource.StateUpgrader {
			return map[int64]resource.StateUpgrader{
				0: {StateUpgrader: func(
					ctx context.Context,
					req resource.UpgradeStateRequest,
					resp *resource.UpgradeStateResponse,
				) {
					if req.RawState == nil {
						return
					}
					dv, err := util.UpgradeDurationRawState(
						built.Type().TerraformType(ctx),
						req.RawState.JSON,
						func(state map[string]any) {
							util.SetDurationField(state, "ttl", time.Second)
						},
					)
					if err != nil {
						resp.Diagnostics.AddError("Failed to upgrade DNS record state", resourcekit.DiagErrorText(err))
						return
					}
					resp.DynamicValue = dv
				}},
			}
		},
		IdentityVersion: 3,
	}
}

// dnsRecordKitList is the list surface. Three filters and a display name are
// the whole of what varies; the streaming, the identity and the model
// conversion are the kit's.
func dnsRecordKitList() resourcekit.ListSpec[ui.DNSRecord] {
	return resourcekit.ListSpec[ui.DNSRecord]{
		ConfigSchema: resourcekit.ListSchema("DNS records", []string{"name", "record_type", "enabled"}),
		// Prefer the key, fall back to the id. A record with no key is not a
		// state the controller should produce, and showing an empty display
		// name instead of an id would make the result unidentifiable.
		DisplayName: func(s *ui.DNSRecord) string {
			if util.OrZero(s.Key) != "" {
				return util.OrZero(s.Key)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.DNSRecord) string{
			"name":        func(s *ui.DNSRecord) string { return util.OrZero(s.Key) },
			"record_type": func(s *ui.DNSRecord) string { return util.OrZero(s.RecordType) },
			"enabled":     func(s *ui.DNSRecord) string { return fmt.Sprintf("%t", util.OrZero(s.Enabled)) },
		},
	}
}

// dnsRecordKitBackend binds the spec to a client. Separate from the spec so the
// method set is named in one place and a wrong name does not compile.
func dnsRecordKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.DNSRecord] {
	return resourcekit.Backend[ui.DNSRecord]{
		Read: func(ctx context.Context, site, id string) (*ui.DNSRecord, error) {
			return client.GetDNSRecord(ctx, site, id)
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteDNSRecord(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.DNSRecord, error) {
			return client.ListDNSRecord(ctx, site)
		},
		GetID: func(s *ui.DNSRecord) string { return s.ID },
		SetID: func(s *ui.DNSRecord, id string) { s.ID = id },
	}
}

func dnsRecordPatchBackend(client *ui.ApiClient) resourcekit.Patcher[dnsRecordKitModel, ui.DNSRecord] {
	return resourcekit.PatchBackend[dnsRecordKitModel, ui.DNSRecord, ui.DNSRecordPatch]{
		Create: resourcekit.CreateFrom[dnsRecordKitModel, ui.DNSRecord, ui.DNSRecordPatch](client.CreateDNSRecord),
		Patch:  client.PatchDNSRecord,
	}
}
