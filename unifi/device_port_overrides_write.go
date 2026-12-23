package unifi

import (
	"context"

	"github.com/ubiquiti-community/go-unifi/unifi"
)

// declaredPortOverride pairs a declared port override with the members the
// config named: every member is omitempty, so the struct alone can't say.
type declaredPortOverride = unifi.DevicePortOverrideWrite

// writeDeclaredPortOverrides writes every declared port in one request. A
// second request could read the array from before the first and restore it.
func writeDeclaredPortOverrides(
	ctx context.Context,
	client *unifi.ApiClient,
	site string,
	device *unifi.Device,
	declared []declaredPortOverride,
) (*unifi.Device, error) {
	return client.UpdateDevicePortOverrideEntries(ctx, site, device, declared)
}
