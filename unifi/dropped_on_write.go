package unifi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// droppedOnWrite reports every populated field of a network that a create of its
// purpose does not send, as one warning per field.
func droppedOnWrite(subject string, network *ui.Network) diag.Diagnostics {
	var diags diag.Diagnostics

	var create any
	switch purpose := util.OrZero(network.Purpose); purpose {
	case ui.PurposeCorporate, ui.PurposeGuest:
		create = &ui.LANCreate{Purpose: purpose}
	case ui.PurposeVLANOnly:
		create = &ui.VLANCreate{}
	case ui.PurposeSiteVPN:
		create = &ui.SiteVPNCreate{}
	default:
		// The write itself refuses a network without a known purpose.
		return diags
	}
	raw, err := json.Marshal(network)
	if err == nil {
		err = json.Unmarshal(raw, create)
	}
	if err == nil {
		raw, err = json.Marshal(create)
	}
	var emitted map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &emitted) != nil {
		return diags
	}

	value := reflect.ValueOf(network).Elem()
	var missing []string
	structType := value.Type()
	for i := range structType.NumField() {
		field := structType.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" || isEmpty(value.Field(i)) {
			continue
		}
		if _, sent := emitted[name]; !sent {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)

	for _, name := range missing {
		diags.AddWarning(
			"Value will not reach the controller",
			fmt.Sprintf(
				"This configuration sets %s, but the UniFi API does not accept it for a %s. "+
					"The apply will succeed and the value will be silently discarded; the "+
					"controller keeps whatever it had. Remove the attribute, or use a "+
					"configuration the controller supports for this kind of network.",
				name, subject),
		)
	}
	return diags
}

// isEmpty counts an empty text or list as unset, as there is no value in it to
// lose. A false or a zero is one the configuration states.
func isEmpty(field reflect.Value) bool {
	if field.Kind() == reflect.Ptr && !field.IsNil() {
		field = field.Elem()
		return field.Kind() == reflect.String && field.IsZero()
	}
	return field.IsZero() || field.Kind() == reflect.Slice && field.Len() == 0
}
