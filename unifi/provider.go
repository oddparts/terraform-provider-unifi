package unifi

import (
	"context"
	"net/url"
	"os"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ provider.Provider                       = &unifiProvider{}
	_ provider.ProviderWithEphemeralResources = &unifiProvider{}
	_ provider.ProviderWithListResources      = &unifiProvider{}
)

// ProviderOption configures a provider instance constructed by New.
type ProviderOption func(*unifiProvider)

// WithClientFactory overrides the UniFi API client constructor used during Configure.
func WithClientFactory(fn func(context.Context, *ui.Config) (*ui.ApiClient, error)) ProviderOption {
	return func(p *unifiProvider) {
		p.clientFactory = fn
	}
}

type unifiProvider struct {
	clientFactory func(context.Context, *ui.Config) (*ui.ApiClient, error)
}

type unifiProviderModel struct {
	ApiKey         types.String `tfsdk:"api_key"`
	Username       types.String `tfsdk:"username"`
	Password       types.String `tfsdk:"password"`
	ApiUrl         types.String `tfsdk:"api_url"`
	Site           types.String `tfsdk:"site"`
	AllowInsecure  types.Bool   `tfsdk:"allow_insecure"`
	CloudConnector types.Bool   `tfsdk:"cloud_connector"`
	HardwareID     types.String `tfsdk:"hardware_id"`
}

// Client wraps the UniFi client with site information.
type Client struct {
	*ui.ApiClient
	Site string

	// clientGroupMu serializes both network-members-group and usergroup
	// create-on-miss across concurrent unifi_client writes. It lives here
	// rather than on clientKitResource because the framework builds a fresh
	// one per RPC.
	clientGroupMu sync.Mutex

	// natIndexLocks serializes unifi_nat creates per site, so two parallel
	// creates cannot pick the same free rule_index. Here for the same
	// reason as clientGroupMu.
	natIndexLocks siteLocks

	// aclIndexLocks does the same for unifi_acl_rule creates.
	aclIndexLocks siteLocks

	// movedZones maps the firewall zone ids Network 11 replaced to the new ones.
	movedZones sync.Map
	// movedPolicies maps the firewall policy ids Network 11 replaced to the
	// policies as they are now.
	movedPolicies sync.Map
	// policyZones names the firewall zones that policies refer to.
	policyZones zoneNames

	// policyOrderLocks keeps a firewall policy from being created or deleted
	// between an order's read of its zone pair and its write.
	policyOrderLocks siteLocks
	// deviceLocks serializes the writes to one device. Its ports, radios and
	// outlets are lists the controller replaces whole, so two writes that read
	// the same list would lose one of the changes.
	deviceLocks siteLocks
}

// GetSiteName returns the site name for this client.
// This method is required to implement the util.Client interface.
func (c *Client) GetSiteName() string {
	return c.Site
}

func New(opts ...ProviderOption) provider.Provider {
	p := &unifiProvider{}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}
	return p
}

//go:generate go run ../cmd/metadata-contract-gen -dir . -output ../internal/generated/metadatacontract/contract_gen.go
func (p *unifiProvider) Metadata(
	ctx context.Context,
	req provider.MetadataRequest,
	resp *provider.MetadataResponse,
) {
	resp.TypeName = "unifi"
}

func (p *unifiProvider) Schema(
	ctx context.Context,
	req provider.SchemaRequest,
	resp *provider.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The UniFi provider is used to interact with UniFi Controller resources. " +
			"The provider needs to be configured with the proper credentials before it can be used.",

		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "API key for the Unifi controller. Can be specified with the `UNIFI_API_KEY` " +
					"environment variable. If this is set, the `username` and `password` fields are ignored.",
				Optional:  true,
				Sensitive: true,
			},
			"username": schema.StringAttribute{
				MarkdownDescription: "Local user name for the Unifi controller API. Can be specified with the `UNIFI_USERNAME` " +
					"environment variable.",
				Optional:  true,
				Sensitive: true,
			},
			"password": schema.StringAttribute{
				MarkdownDescription: "Password for the user accessing the API. Can be specified with the `UNIFI_PASSWORD` " +
					"environment variable.",
				Optional:  true,
				Sensitive: true,
			},
			"api_url": schema.StringAttribute{
				MarkdownDescription: "URL of the controller API. Can be specified with the `UNIFI_API` environment variable. " +
					"You should **NOT** supply the path (`/api`), the provider discovers the appropriate paths. This is " +
					"to support UDM Pro style API paths as well as more standard controller paths.",
				Optional: true,
			},
			"site": schema.StringAttribute{
				MarkdownDescription: "The site in the Unifi controller this provider will manage. Can be specified with " +
					"the `UNIFI_SITE` environment variable. Default: `default`",
				Optional: true,
			},
			"allow_insecure": schema.BoolAttribute{
				MarkdownDescription: "Skip verification of TLS certificates of API requests. You may need to set this to `true` " +
					"if you are using your local API without setting up a signed certificate. Can be specified with the " +
					"`UNIFI_INSECURE` environment variable. Ignored when `cloud_connector` is enabled.",
				Optional: true,
			},
			"cloud_connector": schema.BoolAttribute{
				MarkdownDescription: "Use UniFi Cloud Connector API to access the controller. When enabled, requires `api_key` " +
					"authentication and automatically routes requests through https://api.ui.com. Can be specified with the " +
					"`UNIFI_CLOUD_CONNECTOR` environment variable. The `api_url` field is ignored when this is enabled.",
				Optional: true,
			},
			"hardware_id": schema.StringAttribute{
				MarkdownDescription: "Hardware ID of the UniFi console to connect to when using Cloud Connector. " +
					"If not specified, defaults to the first console where owner=true. Can be specified with the " +
					"`UNIFI_HARDWARE_ID` environment variable. Only used when `cloud_connector` is enabled.",
				Optional: true,
			},
		},
	}
}

// boolOrEnv reads the environment only for a value the configuration leaves
// out, so that an explicit false holds.
func boolOrEnv(value types.Bool, name string) bool {
	if value.IsNull() {
		return os.Getenv(name) == "true"
	}
	return value.ValueBool()
}

func unknownConfigError(name string) diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(
		path.Root(name),
		"Unknown Provider Configuration",
		"The value of "+name+" is not known yet, because it comes from something that has still to be "+
			"applied. The provider sent nothing, as the controller to use is not certain. Apply what the "+
			"value comes from first, with -target, and then everything. Or give a value that is known "+
			"during the plan, such as an input variable.",
	)
}

// refuseUnknown stops at a value that is known only after another apply. The
// environment or a default in its place can name another controller.
func refuseUnknown(config unifiProviderModel, cloudConnector, hasAPIKey bool) diag.Diagnostics {
	used := []struct {
		name  string
		value attr.Value
		used  bool
	}{
		{"cloud_connector", config.CloudConnector, true},
		{"api_url", config.ApiUrl, !cloudConnector},
		{"allow_insecure", config.AllowInsecure, !cloudConnector},
		{"hardware_id", config.HardwareID, cloudConnector},
		{"api_key", config.ApiKey, true},
		{"username", config.Username, !cloudConnector && !hasAPIKey},
		{"password", config.Password, !cloudConnector && !hasAPIKey},
		{"site", config.Site, true},
	}
	var diags diag.Diagnostics
	for _, a := range used {
		if a.used && a.value.IsUnknown() {
			diags.Append(unknownConfigError(a.name))
		}
	}
	return diags
}

// origin is an address without the login, path and query it can hold.
func origin(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

func (p *unifiProvider) Configure(
	ctx context.Context,
	req provider.ConfigureRequest,
	resp *provider.ConfigureResponse,
) {
	var config unifiProviderModel
	diags := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiUrl := config.ApiUrl.ValueString()
	if apiUrl == "" {
		if v := os.Getenv("UNIFI_API"); v != "" {
			apiUrl = v
		}
	}

	username := config.Username.ValueString()
	if username == "" {
		if v := os.Getenv("UNIFI_USERNAME"); v != "" {
			username = v
		}
	}

	password := config.Password.ValueString()
	if password == "" {
		if v := os.Getenv("UNIFI_PASSWORD"); v != "" {
			password = v
		}
	}

	apiKey := config.ApiKey.ValueString()
	if apiKey == "" {
		if v := os.Getenv("UNIFI_API_KEY"); v != "" {
			apiKey = v
		}
	}

	// Check unknown cloud_connector before boolOrEnv/refuseUnknown so we don't
	// misread it as false and blame local-controller fields.
	if config.CloudConnector.IsUnknown() {
		resp.Diagnostics.Append(unknownConfigError("cloud_connector"))
		return
	}

	allowInsecure := boolOrEnv(config.AllowInsecure, "UNIFI_INSECURE")
	cloudConnector := boolOrEnv(config.CloudConnector, "UNIFI_CLOUD_CONNECTOR")

	resp.Diagnostics.Append(refuseUnknown(config, cloudConnector, apiKey != "")...)
	if resp.Diagnostics.HasError() {
		return
	}

	hardwareID := config.HardwareID.ValueString()
	if hardwareID == "" {
		if v := os.Getenv("UNIFI_HARDWARE_ID"); v != "" {
			hardwareID = v
		}
	}

	site := config.Site.ValueString()
	if site == "" {
		if v := os.Getenv("UNIFI_SITE"); v != "" {
			site = v
		}
	}
	if site == "" {
		site = "default"
	}

	ctx = tflog.SetField(ctx, "unifi_api_url", origin(apiUrl))
	ctx = tflog.SetField(ctx, "unifi_site", site)
	ctx = tflog.SetField(ctx, "unifi_allow_insecure", allowInsecure)
	ctx = tflog.SetField(ctx, "unifi_cloud_connector", cloudConnector)

	tflog.Debug(ctx, "Creating Unifi client")

	if cloudConnector {
		if apiKey == "" {
			resp.Diagnostics.AddAttributeError(
				path.Root("api_key"),
				"Missing API Key for Cloud Connector",
				"Cloud Connector mode requires an API key. Username/password authentication is not supported.",
			)
		}
		allowInsecure = false
	} else {
		if apiUrl == "" {
			resp.Diagnostics.AddAttributeError(
				path.Root("api_url"),
				"Missing API URL Configuration",
				"While configuring the provider, the API URL was not found in the configuration or UNIFI_API environment variable.",
			)
		}

		if apiKey == "" && (username == "" || password == "") {
			resp.Diagnostics.AddAttributeError(
				path.Root("api_key"),
				"Missing Authentication Configuration",
				"Either api_key or both username and password must be provided.",
			)
		}
	}

	if resp.Diagnostics.HasError() {
		return
	}

	newClient := p.clientFactory
	if newClient == nil {
		newClient = ui.New
	}
	client, err := newClient(ctx, &ui.Config{
		BaseURL:        apiUrl,
		AllowInsecure:  allowInsecure,
		Username:       username,
		Password:       password,
		APIKey:         apiKey,
		CloudConnector: cloudConnector,
		HardwareID:     hardwareID,
		UserAgent:      "terraform-provider-unifi",
		Logger:         NewLogger(ctx),
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Connect to UniFi Controller",
			"Could not create the UniFi API client. With username/password auth the "+
				"controller may have rate-limited the login (UniFi throttles "+
				"POST /api/auth/login under rapid or back-to-back runs); using API-key "+
				"authentication (the `api_key` argument or `UNIFI_API_KEY`) skips the "+
				"per-run login entirely and avoids this. Underlying error: "+resourcekit.DiagErrorText(err),
		)
		return
	}

	configuredClient := &Client{
		ApiClient: client,
		Site:      site,
	}

	resp.DataSourceData = configuredClient
	resp.ResourceData = configuredClient
	resp.EphemeralResourceData = configuredClient
	resp.ActionData = configuredClient
	resp.ListResourceData = configuredClient
}

func (p *unifiProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewRadiusUserResource,
		NewDeprecatedAccountResource,
		NewAPGroupResource,
		NewBGPResource,
		NewContentFilteringResource,
		NewDeviceFrameworkResource,
		NewDHCPOptionResource,
		NewDpiAppResource,
		NewDpiGroupResource,
		NewDNSRecordFrameworkResource,
		NewDynamicDNSResource,
		NewFirewallGroupFrameworkResource,
		NewFirewallPolicyResource,
		NewFirewallPolicyOrderResource,
		NewFirewallRuleResource,
		NewFirewallZoneResource,
		NewGlobalConfigNetworkResource,
		NewHotspotOpResource,
		NewHotspotPackageResource,
		NewNatResource,
		NewNetworkResource,
		NewOspfRouterResource,
		NewPortForwardResource,
		NewPortProfileFrameworkResource,
		NewPowerSupervisorResource,
		NewQosRuleResource,
		NewAclRuleResource,
		NewWanSlaResource,
		NewRadiusProfileResource,
		NewScheduleTaskResource,
		NewSettingResource,
		NewSiteFrameworkResource,
		NewSiteToSiteVPNResource,
		NewStaticRouteFrameworkResource,
		NewClientResource,
		NewWANResource,
		NewWLANFrameworkResource,
		NewWLANGroupResource,
		NewVPNClientResource,
		NewVPNServerResource,
		NewWireguardPeerResource,
		NewClientQosRateResource,
		NewTrafficRouteResource,
	}
}

func (p *unifiProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewClientDataSource,
		NewClientInfoDataSource,
		NewClientInfoListDataSource,
		NewClientListDataSource,
		NewNetworkDataSource,
		NewRadiusUserDataSource,
		NewDeprecatedAccountDataSource,
		NewAPGroupDataSource,
		NewFirewallZoneDataSource,
		NewDNSRecordDataSource,
		NewPortProfileDataSource,
		NewRadiusProfileDataSource,
		NewClientQosRateDataSource,
		NewDeviceDataSource,
		NewWLANDataSource,
		NewFirewallGroupDataSource,
		NewWANDataSource,
		NewVPNServerDataSource,
	}
}

func (p *unifiProvider) EphemeralResources(
	ctx context.Context,
) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *unifiProvider) Actions(
	ctx context.Context,
) []func() action.Action {
	return []func() action.Action{
		NewPortAction,
		NewDeviceRestartAction,
		NewDeviceLocateAction,
		NewDeviceUpgradeAction,
		NewPortPowerCycleAction,
	}
}

// ListResources implements [provider.ProviderWithListResources].
func (p *unifiProvider) ListResources(context.Context) []func() list.ListResource {
	return []func() list.ListResource{
		NewAPGroupListResource,
		NewClientListResource,
		NewNetworkListResource,
		NewVPNClientListResource,
		NewVPNServerListResource,
		NewTrafficRouteListResource,
		NewRadiusUserListResource,
		NewDHCPOptionListResource,
		NewDpiAppListResource,
		NewDpiGroupListResource,
		NewDNSRecordListResource,
		NewDynamicDNSListResource,
		NewRadiusProfileListResource,
		NewFirewallRuleListResource,
		NewFirewallZoneListResource,
		NewHotspotOpListResource,
		NewPortForwardListResource,
		NewStaticRouteListResource,
		NewWANListResource,
		NewSiteToSiteVPNListResource,
		NewWLANListResource,
		NewWLANGroupListResource,
		NewScheduleTaskListResource,
		NewPowerSupervisorListResource,
		NewQosRuleListResource,
		NewAclRuleListResource,
		NewWanSlaListResource,
		NewClientQosRateListResource,
		NewSiteListResource,
		NewWireguardPeerListResource,
		NewFirewallGroupListResource,
		NewPortProfileListResource,
		NewDeviceListResource,
		NewFirewallPolicyListResource,
		NewFirewallPolicyOrderListResource,
		NewNatListResource,
		NewContentFilteringListResource,
		NewOspfRouterListResource,
		NewHotspotPackageListResource,
	}
}
