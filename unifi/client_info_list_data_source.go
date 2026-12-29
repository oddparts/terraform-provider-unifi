package unifi

import (
	"context"
	"errors"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/datasource_client_info_list"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/models"
	gounifi "oddparts.dev/go-unifi/unifi"
)

var _ datasource.DataSource = &clientInfoListDataSource{}

func NewClientInfoListDataSource() datasource.DataSource {
	return &clientInfoListDataSource{}
}

type clientInfoListDataSource struct {
	dataSourceWithClient
}

type clientInfoListDataSourceModel struct {
	Site     types.String   `tfsdk:"site"`
	Clients  types.List     `tfsdk:"clients"`
	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func (d *clientInfoListDataSource) Metadata(
	ctx context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_client_info_list"
}

func (d *clientInfoListDataSource) Schema(
	ctx context.Context,
	req datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = datasource_client_info_list.ClientInfoListDsDataSourceSchema(ctx)
	// Grafted rather than generated, as everywhere else: timeouts.Attributes
	// is a call, not a literal, so the code specification cannot carry it.
	resp.Schema.Attributes["timeouts"] = timeouts.Attributes(ctx)
}

func (d *clientInfoListDataSource) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	var data clientInfoListDataSourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	readTimeout, timeoutDiags := data.Timeouts.Read(ctx, 20*time.Minute)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	site := data.Site.ValueString()
	// Tracks whether the site was explicit: an explicit site's 404 is likely a
	// misconfiguration and stays a hard error, while the default site's 404 commonly means the endpoint is unsupported on this controller.
	siteExplicitlySet := !data.Site.IsNull() && !data.Site.IsUnknown()
	if site == "" {
		site = d.client.Site
	}

	clientInfoList, err := d.client.ListClientInfo(ctx, site)
	if err != nil {
		var notFoundErr *gounifi.NotFoundError
		if errors.As(err, &notFoundErr) && !siteExplicitlySet {
			resp.Diagnostics.AddWarning(
				"Active Clients Endpoint Not Available",
				"The active clients API endpoint returned 404. This may mean the feature "+
					"is not enabled or supported on your controller. An empty client list will be returned. "+
					"Original error: "+resourcekit.DiagErrorText(err),
			)
			clientInfoList = gounifi.ClientList{}
		} else {
			resp.Diagnostics.AddError(
				"Error Reading Clients",
				"Could not read active clients: "+resourcekit.DiagErrorText(err),
			)
			return
		}
	}

	clientObjects := make([]basetypes.ObjectValue, len(clientInfoList))
	for i, ci := range clientInfoList {
		v := models.ClientInfoAttrValues(ctx, &ci)
		o, d := types.ObjectValue(models.AttributeTypes(), v)
		if resp.Diagnostics.Append(d...); resp.Diagnostics.HasError() {
			return
		}
		clientObjects[i] = o
	}

	if clist, d := types.ListValueFrom(
		ctx,
		types.ObjectType{AttrTypes: models.AttributeTypes()},
		clientObjects,
	); d.HasError() {
		resp.Diagnostics.Append(d...)
		return
	} else {
		data.Clients = clist
	}

	data.Site = types.StringValue(site)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
