package unifi

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// An empty write-only secret is refused, also when it is known only during the
// apply. Its version stays unused, so the corrected value goes out under it.
func TestEmptyWriteOnlySecretIsRefused(t *testing.T) {
	for typeName, tc := range map[string]struct {
		cols   []*wireCollection
		stored string
		config func(secret any, version int) map[string]any
		// held is the version in state.
		held func(r *wireResource) tftypes.Value
	}{
		"unifi_wlan": {
			[]*wireCollection{wlanCollection(), apGroupCollection()},
			"x_passphrase",
			func(secret any, version int) map[string]any {
				return merged(wlanBase(), map[string]any{"passphrase_wo": secret, "passphrase_wo_version": version})
			},
			func(r *wireResource) tftypes.Value { return r.attr(t, "passphrase_wo_version") },
		},
		"unifi_site_to_site_vpn": {
			[]*wireCollection{siteToSiteVPNCollection()},
			"x_ipsec_pre_shared_key",
			func(secret any, version int) map[string]any {
				return merged(siteToSiteVPNBase(), map[string]any{"pre_shared_key_wo": secret, "pre_shared_key_wo_version": version})
			},
			func(r *wireResource) tftypes.Value { return r.attr(t, "pre_shared_key_wo_version") },
		},
		"unifi_vpn_client": {
			[]*wireCollection{networkCollection()},
			"x_wireguard_private_key",
			func(secret any, version int) map[string]any {
				return vpnClientManual(map[string]any{
					"private_key": nil, "private_key_wo": secret, "private_key_wo_version": version,
				})
			},
			func(r *wireResource) tftypes.Value {
				var block map[string]tftypes.Value
				if err := r.attr(t, "wireguard").As(&block); err != nil {
					t.Fatal(err)
				}
				return block["private_key_wo_version"]
			},
		},
	} {
		t.Run(typeName, func(t *testing.T) {
			c := newWireController(t, tc.cols...)
			r := newWireResource(t, c.url, typeName)
			r.apply(t, tc.config("secret-one", 1))
			c.takeWrites()

			empty := r.config(t, tc.config("", 2))
			valid, err := r.server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: typeName, Config: dynamicValue(t, r.typ, empty),
				ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
			})
			if err != nil || protoErrorText(valid.Diagnostics) == "" {
				t.Errorf("an empty secret is valid: %v", err)
			}

			_, plan := r.plan(t, r.config(t, tc.config(tftypes.UnknownValue, 2)))
			applied, err := r.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
				TypeName: typeName, PriorState: dynamicValue(t, r.typ, r.state), PlannedState: plan.PlannedState,
				Config: dynamicValue(t, r.typ, empty), PlannedPrivate: plan.PlannedPrivate, PlannedIdentity: plan.PlannedIdentity,
			})
			if err != nil {
				t.Fatal(err)
			}
			if text := protoErrorText(applied.Diagnostics); !strings.Contains(text, "Empty Write-Only Value") {
				t.Errorf("the apply says %q", text)
			}
			if writes := c.takeWrites(); len(writes) != 0 {
				t.Errorf("the refused apply sent %v", writes)
			}
			if r.state, err = applied.NewState.Unmarshal(r.typ); err != nil {
				t.Fatal(err)
			}
			if version := tc.held(r); !version.Equal(tftypes.NewValue(tftypes.Number, 1)) {
				t.Errorf("the version in state is %s, want 1", version)
			}
			r.apply(t, tc.config("secret-two", 2))
			if got := tc.cols[0].docs[0][tc.stored]; got != "secret-two" {
				t.Errorf("%s = %v, want the corrected value", tc.stored, got)
			}
		})
	}
}
