package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// A section write replaces a nested value whole, and the SDK's structs drop
// the keys they do not model, so those are carried over from the stored one.

// encodedPatch is a section patch already in wire form.
type encodedPatch struct {
	key     string
	members map[string]any
}

func (p encodedPatch) SettingKey() string { return p.key }

func (p encodedPatch) MarshalJSON() ([]byte, error) { return json.Marshal(p.members) }

// storedSetting is one section as the controller holds it, every key included.
func storedSetting(ctx context.Context, client *ui.ApiClient, site, key string) (map[string]any, error) {
	stored, err := client.ListSettings(ctx, site)
	if err != nil {
		return nil, err
	}
	for _, section := range stored {
		if section.Key == key {
			return section.Data, nil
		}
	}
	return nil, &ui.NotFoundError{}
}

// wireMembers is v as the members of a JSON object.
func wireMembers(v any) (map[string]any, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var members map[string]any
	return members, decoder.Decode(&members)
}

// keepStored copies into sent every stored key this provider does not manage.
func keepStored(sent, stored any, managed ...string) {
	to, ok := sent.(map[string]any)
	from, ok2 := stored.(map[string]any)
	if !ok || !ok2 {
		return
	}
	for name, value := range from {
		if !slices.Contains(managed, name) {
			to[name] = value
		}
	}
}

// keepingPatcher is settingPatcher for a section whose nested member holds
// keys the provider does not manage; merge carries them into what is sent.
func keepingPatcher[M, S, P any, PS interface {
	*S
	settings.Setting
}, PP interface {
	*P
	settings.Patch
}](client *ui.ApiClient, member string, merge func(sent, stored any)) resourcekit.Patcher[M, S] {
	return resourcekit.PatchBackend[M, S, P]{
		Patch: func(ctx context.Context, site, _ string, p *P) (*S, error) {
			key := PP(p).SettingKey()
			members, err := wireMembers(p)
			if err != nil {
				return nil, err
			}
			if sent, ok := members[member]; ok {
				stored, err := storedSetting(ctx, client, site, key)
				var notFound *ui.NotFoundError
				if err != nil && !errors.As(err, &notFound) {
					return nil, err
				}
				merge(sent, stored[member])
			}
			out := new(S)
			if err := client.PatchSetting(ctx, site, encodedPatch{key, members}, PS(out)); err != nil {
				return nil, err
			}
			return out, nil
		},
	}
}
