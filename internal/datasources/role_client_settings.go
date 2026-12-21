package datasources

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
	"github.com/stackopshq/terraform-provider-pangolin/internal/tfconv"
)

var _ datasource.DataSource = &RoleClientSettingsDataSource{}

// RoleClientSettingsDataSource reads the client settings of a Pangolin role.
type RoleClientSettingsDataSource struct {
	client *client.Client
}

// RoleClientSettingsDataSourceModel describes the data source data model.
type RoleClientSettingsDataSourceModel struct {
	RoleID                  types.Int64  `tfsdk:"role_id"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	OverrideDNS             types.Bool   `tfsdk:"override_dns"`
	TunnelDNS               types.Bool   `tfsdk:"tunnel_dns"`
	PrimaryDNS              types.String `tfsdk:"primary_dns"`
	SecondaryDNS            types.String `tfsdk:"secondary_dns"`
	MatchDomains            types.Set    `tfsdk:"match_domains"`
	MTU                     types.Int64  `tfsdk:"mtu"`
	ExitNodeSiteResourceID  types.Int64  `tfsdk:"exit_node_site_resource_id"`
	ExitNodeLocked          types.Bool   `tfsdk:"exit_node_locked"`
	ExitNodeTakesPrecedence types.Bool   `tfsdk:"exit_node_takes_precedence"`
	PreferLocalRoutes       types.Bool   `tfsdk:"prefer_local_routes"`
}

// NewRoleClientSettingsDataSource returns a new data source factory.
func NewRoleClientSettingsDataSource() datasource.DataSource {
	return &RoleClientSettingsDataSource{}
}

func (d *RoleClientSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_client_settings"
}

func (d *RoleClientSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the client settings (DNS, split DNS, MTU, exit node) that Pangolin pushes to the clients of a role's members. " +
			"A role without stored settings returns the server defaults: disabled, every other value null. Requires Pangolin 1.27.0 or later with a license that includes client settings.",
		Attributes: map[string]schema.Attribute{
			"role_id":                    schema.Int64Attribute{Description: "The ID of the role to read.", Required: true},
			"enabled":                    schema.BoolAttribute{Description: "Whether the settings are applied to the role's members.", Computed: true},
			"override_dns":               schema.BoolAttribute{Description: "Whether clients use `primary_dns` and `secondary_dns` instead of their system resolvers.", Computed: true},
			"tunnel_dns":                 schema.BoolAttribute{Description: "Whether DNS queries are sent through the tunnel.", Computed: true},
			"primary_dns":                schema.StringAttribute{Description: "Primary DNS server.", Computed: true},
			"secondary_dns":              schema.StringAttribute{Description: "Secondary DNS server.", Computed: true},
			"match_domains":              schema.SetAttribute{Description: "Split DNS domain patterns that use the configured DNS servers.", ElementType: types.StringType, Computed: true},
			"mtu":                        schema.Int64Attribute{Description: "Tunnel MTU.", Computed: true},
			"exit_node_site_resource_id": schema.Int64Attribute{Description: "The ID of the gateway site resource clients use as exit node.", Computed: true},
			"exit_node_locked":           schema.BoolAttribute{Description: "Whether users are prevented from changing the exit node.", Computed: true},
			"exit_node_takes_precedence": schema.BoolAttribute{Description: "Whether the exit node takes precedence over other routes.", Computed: true},
			"prefer_local_routes":        schema.BoolAttribute{Description: "Whether local network routes are preferred over tunnel routes.", Computed: true},
		},
	}
}

func (d *RoleClientSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected DataSource Configure Type", "Expected *client.Client")
		return
	}
	d.client = c
}

func (d *RoleClientSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg RoleClientSettingsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := d.client.GetRoleClientSettings(ctx, int(cfg.RoleID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read role client settings", err.Error())
		return
	}

	cfg.Enabled = types.BoolValue(s.Enabled)
	cfg.OverrideDNS = tfconv.BoolFromPtr(s.OverrideDNS)
	cfg.TunnelDNS = tfconv.BoolFromPtr(s.TunnelDNS)
	cfg.PrimaryDNS = tfconv.StringFromPtr(s.PrimaryDNS)
	cfg.SecondaryDNS = tfconv.StringFromPtr(s.SecondaryDNS)
	cfg.MTU = tfconv.Int64FromIntPtr(s.MTU)
	cfg.ExitNodeSiteResourceID = tfconv.Int64FromIntPtr(s.ExitNodeSiteResourceID)
	cfg.ExitNodeLocked = types.BoolValue(s.ExitNodeLocked)
	cfg.ExitNodeTakesPrecedence = tfconv.BoolFromPtr(s.ExitNodeTakesPrecedence)
	cfg.PreferLocalRoutes = tfconv.BoolFromPtr(s.PreferLocalRoutes)
	cfg.MatchDomains = types.SetNull(types.StringType)
	if len(s.MatchDomains) > 0 {
		set, diags := types.SetValueFrom(ctx, types.StringType, s.MatchDomains)
		resp.Diagnostics.Append(diags...)
		cfg.MatchDomains = set
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
