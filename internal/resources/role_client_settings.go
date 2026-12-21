package resources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
	"github.com/stackopshq/terraform-provider-pangolin/internal/tfconv"
)

var (
	_ resource.Resource                   = &RoleClientSettingsResource{}
	_ resource.ResourceWithImportState    = &RoleClientSettingsResource{}
	_ resource.ResourceWithValidateConfig = &RoleClientSettingsResource{}
)

// The server trims match domains, so a padded entry would never round-trip.
var matchDomainPattern = regexp.MustCompile(`^\S(.*\S)?$`)

// RoleClientSettingsResource manages the client settings of a Pangolin role.
type RoleClientSettingsResource struct {
	client *client.Client
}

// RoleClientSettingsModel describes the resource data model.
type RoleClientSettingsModel struct {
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

// NewRoleClientSettingsResource returns a new resource factory.
func NewRoleClientSettingsResource() resource.Resource {
	return &RoleClientSettingsResource{}
}

func (r *RoleClientSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role_client_settings"
}

func (r *RoleClientSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the client settings (DNS, split DNS, MTU, exit node) that Pangolin pushes to the clients of a role's members. " +
			"Settings are never merged across roles: a client whose user has several enabled roles gets only the enabled role with the lowest role ID.\n\n" +
			"Requires Pangolin 1.27.0 or later with a license that includes client settings. " +
			"Creating the resource replaces any settings the role already has; import to adopt them instead. " +
			"Destroying the resource disables the settings and clears every value, because the API has no delete route.",
		Attributes: map[string]schema.Attribute{
			"role_id": schema.Int64Attribute{
				Description: "The ID of the role whose members receive these settings.",
				Required:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the settings are applied to the role's members. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"override_dns": schema.BoolAttribute{
				Description: "Whether clients use `primary_dns` and `secondary_dns` instead of their system resolvers.",
				Optional:    true,
			},
			"tunnel_dns": schema.BoolAttribute{
				Description: "Whether DNS queries are sent through the tunnel.",
				Optional:    true,
			},
			"primary_dns": schema.StringAttribute{
				Description: "Primary DNS server, an IPv4 or IPv6 address.",
				Optional:    true,
				Validators:  []validator.String{ipAddressValidator{}},
			},
			"secondary_dns": schema.StringAttribute{
				Description: "Secondary DNS server, an IPv4 or IPv6 address.",
				Optional:    true,
				Validators:  []validator.String{ipAddressValidator{}},
			},
			"match_domains": schema.SetAttribute{
				Description: "Split DNS: only names matching these domain patterns (e.g. `corp.example.com`, `*.int.example.com`) use the configured DNS servers. " +
					"1 to 256 entries of up to 255 characters; omit the attribute rather than setting an empty set.",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 256),
					setvalidator.ValueStringsAre(
						stringvalidator.LengthAtMost(255),
						stringvalidator.RegexMatches(matchDomainPattern, "must not be empty or have leading or trailing whitespace"),
					),
				},
			},
			"mtu": schema.Int64Attribute{
				Description: "Tunnel MTU, 576 to 65535.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(576, 65535)},
			},
			"exit_node_site_resource_id": schema.Int64Attribute{
				Description: "The ID of a gateway site resource in the role's organization that clients use as exit node.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"exit_node_locked": schema.BoolAttribute{
				Description: "Whether users are prevented from changing the exit node. Requires `exit_node_site_resource_id`. Defaults to `false`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"exit_node_takes_precedence": schema.BoolAttribute{
				Description: "Whether the exit node takes precedence over other routes.",
				Optional:    true,
			},
			"prefer_local_routes": schema.BoolAttribute{
				Description: "Whether local network routes are preferred over tunnel routes.",
				Optional:    true,
			},
		},
	}
}

// ValidateConfig rejects exit_node_locked without an exit node: the server
// silently stores it as false, which would show as a diff on every plan.
func (r *RoleClientSettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var locked types.Bool
	var exitNode types.Int64
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("exit_node_locked"), &locked)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("exit_node_site_resource_id"), &exitNode)...)
	if resp.Diagnostics.HasError() || locked.IsUnknown() || exitNode.IsUnknown() {
		return
	}
	if locked.ValueBool() && exitNode.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("exit_node_locked"), "exit_node_locked requires an exit node",
			"Set exit_node_site_resource_id when exit_node_locked is true.")
	}
}

func (r *RoleClientSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", "Expected *client.Client")
		return
	}
	r.client = c
}

func (r *RoleClientSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan RoleClientSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *RoleClientSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan RoleClientSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.write(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// write sends the complete settings object the strict update route requires.
func (r *RoleClientSettingsResource) write(ctx context.Context, plan RoleClientSettingsModel) diag.Diagnostics {
	settings, diags := roleClientSettingsFromModel(ctx, plan)
	if diags.HasError() {
		return diags
	}
	if err := r.client.SetRoleClientSettings(ctx, int(plan.RoleID.ValueInt64()), settings); err != nil {
		diags.AddError("Failed to set role client settings", err.Error())
	}
	return diags
}

func (r *RoleClientSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state RoleClientSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings, err := r.client.GetRoleClientSettings(ctx, int(state.RoleID.ValueInt64()))
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read role client settings", err.Error())
		return
	}
	next, diags := roleClientSettingsToModel(ctx, state.RoleID.ValueInt64(), settings)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &next)...)
}

func (r *RoleClientSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state RoleClientSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.SetRoleClientSettings(ctx, int(state.RoleID.ValueInt64()), &client.RoleClientSettings{})
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Failed to clear role client settings", err.Error())
	}
}

func (r *RoleClientSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	roleID, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Cannot parse role ID %q as integer", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("role_id"), roleID)...)
}

// roleClientSettingsFromModel builds the complete update body from the plan;
// null attributes are sent as null.
func roleClientSettingsFromModel(ctx context.Context, m RoleClientSettingsModel) (*client.RoleClientSettings, diag.Diagnostics) {
	var diags diag.Diagnostics
	s := &client.RoleClientSettings{
		Enabled:                 m.Enabled.ValueBool(),
		OverrideDNS:             m.OverrideDNS.ValueBoolPointer(),
		TunnelDNS:               m.TunnelDNS.ValueBoolPointer(),
		PrimaryDNS:              m.PrimaryDNS.ValueStringPointer(),
		SecondaryDNS:            m.SecondaryDNS.ValueStringPointer(),
		MTU:                     intPtrFromInt64(m.MTU),
		ExitNodeSiteResourceID:  intPtrFromInt64(m.ExitNodeSiteResourceID),
		ExitNodeLocked:          m.ExitNodeLocked.ValueBool(),
		ExitNodeTakesPrecedence: m.ExitNodeTakesPrecedence.ValueBoolPointer(),
		PreferLocalRoutes:       m.PreferLocalRoutes.ValueBoolPointer(),
	}
	if !m.MatchDomains.IsNull() && !m.MatchDomains.IsUnknown() {
		diags.Append(m.MatchDomains.ElementsAs(ctx, &s.MatchDomains, false)...)
	}
	return s, diags
}

// roleClientSettingsToModel maps the API object to state. An empty domain
// list maps to null, the way the server stores it.
func roleClientSettingsToModel(ctx context.Context, roleID int64, s *client.RoleClientSettings) (RoleClientSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := RoleClientSettingsModel{
		RoleID:                  types.Int64Value(roleID),
		Enabled:                 types.BoolValue(s.Enabled),
		OverrideDNS:             tfconv.BoolFromPtr(s.OverrideDNS),
		TunnelDNS:               tfconv.BoolFromPtr(s.TunnelDNS),
		PrimaryDNS:              tfconv.StringFromPtr(s.PrimaryDNS),
		SecondaryDNS:            tfconv.StringFromPtr(s.SecondaryDNS),
		MTU:                     tfconv.Int64FromIntPtr(s.MTU),
		ExitNodeSiteResourceID:  tfconv.Int64FromIntPtr(s.ExitNodeSiteResourceID),
		ExitNodeLocked:          types.BoolValue(s.ExitNodeLocked),
		ExitNodeTakesPrecedence: tfconv.BoolFromPtr(s.ExitNodeTakesPrecedence),
		PreferLocalRoutes:       tfconv.BoolFromPtr(s.PreferLocalRoutes),
		MatchDomains:            types.SetNull(types.StringType),
	}
	if len(s.MatchDomains) > 0 {
		set, d := types.SetValueFrom(ctx, types.StringType, s.MatchDomains)
		diags.Append(d...)
		m.MatchDomains = set
	}
	return m, diags
}

func intPtrFromInt64(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

// ipAddressValidator accepts an IPv4 or IPv6 address, as the server does.
type ipAddressValidator struct{}

func (ipAddressValidator) Description(_ context.Context) string {
	return "value must be an IPv4 or IPv6 address"
}

func (v ipAddressValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ipAddressValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if net.ParseIP(req.ConfigValue.ValueString()) == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address", v.Description(ctx))
	}
}
