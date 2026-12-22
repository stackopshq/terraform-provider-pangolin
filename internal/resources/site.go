package resources

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
)

var (
	_ resource.Resource                = &SiteResource{}
	_ resource.ResourceWithImportState = &SiteResource{}
)

// SiteResource defines the resource implementation.
type SiteResource struct {
	client *client.Client
}

// SiteResourceModel describes the resource data model.
type SiteResourceModel struct {
	ID                  types.Int64  `tfsdk:"id"`
	NiceID              types.String `tfsdk:"nice_id"`
	Name                types.String `tfsdk:"name"`
	Type                types.String `tfsdk:"type"`
	Online              types.Bool   `tfsdk:"online"`
	Address             types.String `tfsdk:"address"`
	NewtID              types.String `tfsdk:"newt_id"`
	NewtSecret          types.String `tfsdk:"newt_secret"`
	DockerSocketEnabled types.Bool   `tfsdk:"docker_socket_enabled"`
}

// NewSiteResource returns a new resource factory.
func NewSiteResource() resource.Resource {
	return &SiteResource{}
}

func (r *SiteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_site"
}

func (r *SiteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Pangolin site (tunnel connector).",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Description: "The numeric ID of the site.",
				Computed:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"nice_id": schema.StringAttribute{
				Description: "The human-readable ID of the site, unique in the organization. Leave unset to let Pangolin generate one.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name of the site.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"type": schema.StringAttribute{
				Description: "The type of the site (e.g. 'newt').",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"online": schema.BoolAttribute{
				Description: "Whether the site is online.",
				Computed:    true,
			},
			"address": schema.StringAttribute{
				Description: "The WireGuard address of the site.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"newt_id": schema.StringAttribute{
				Description: "The Newt client ID of this site. Leave unset to let Pangolin generate one. Set at creation time; changing it replaces the site.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"newt_secret": schema.StringAttribute{
				Description: "The Newt client secret of this site. Leave unset to let Pangolin generate one. Set at creation time and not retrievable from the API afterwards; changing it replaces the site. Not available after `terraform import`; leave unset after importing unless replacing the site.",
				Optional:    true,
				Computed:    true,
				Sensitive:   true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"docker_socket_enabled": schema.BoolAttribute{
				Description: "Enable Docker socket access on this site. Defaults to `true` to match the Pangolin API default.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
		},
	}
}

func (r *SiteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SiteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SiteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Get site defaults (newtId, secret, address)
	defaults, err := r.client.GetSiteDefaults(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to get site defaults", err.Error())
		return
	}

	// User-configured credentials and nice ID override Pangolin's defaults.
	newtID := defaults.NewtID
	if !plan.NewtID.IsNull() && !plan.NewtID.IsUnknown() {
		newtID = plan.NewtID.ValueString()
	}
	newtSecret := defaults.NewtSecret
	if !plan.NewtSecret.IsNull() && !plan.NewtSecret.IsUnknown() {
		newtSecret = plan.NewtSecret.ValueString()
	}
	niceID := ""
	if !plan.NiceID.IsNull() && !plan.NiceID.IsUnknown() {
		niceID = plan.NiceID.ValueString()
	}

	site, err := r.client.CreateSite(ctx, &client.CreateSiteRequest{
		Name:    plan.Name.ValueString(),
		NiceID:  niceID,
		Type:    "newt",
		NewtID:  newtID,
		Secret:  newtSecret,
		Address: defaults.Address,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create site", err.Error())
		return
	}

	plan.ID = types.Int64Value(int64(site.SiteID))
	plan.NiceID = types.StringValue(site.NiceID)
	plan.Type = types.StringValue(site.Type)
	plan.Online = types.BoolValue(site.Online)
	plan.Address = types.StringValue(site.Address)
	plan.NewtID = types.StringValue(newtID)
	plan.NewtSecret = types.StringValue(newtSecret)
	plan.DockerSocketEnabled = types.BoolValue(site.DockerSocketEnabled)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SiteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SiteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	site, err := r.client.GetSite(ctx, int(state.ID.ValueInt64()))
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read site", err.Error())
		return
	}

	state.NiceID = types.StringValue(site.NiceID)
	state.Name = types.StringValue(site.Name)
	state.Type = types.StringValue(site.Type)
	state.Online = types.BoolValue(site.Online)
	state.Address = types.StringValue(site.Address)
	state.DockerSocketEnabled = types.BoolValue(site.DockerSocketEnabled)
	if site.NewtID != "" {
		state.NewtID = types.StringValue(site.NewtID)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SiteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SiteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state SiteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updateReq := &client.UpdateSiteRequest{
		Name:                plan.Name.ValueString(),
		DockerSocketEnabled: plan.DockerSocketEnabled.ValueBool(),
	}
	if !plan.NiceID.IsNull() && !plan.NiceID.IsUnknown() && !plan.NiceID.Equal(state.NiceID) {
		updateReq.NiceID = plan.NiceID.ValueString()
	}

	site, err := r.client.UpdateSite(ctx, int(plan.ID.ValueInt64()), updateReq)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update site", err.Error())
		return
	}

	plan.NiceID = types.StringValue(site.NiceID)
	plan.Name = types.StringValue(site.Name)
	plan.Type = types.StringValue(site.Type)
	plan.Online = types.BoolValue(site.Online)
	plan.Address = types.StringValue(site.Address)
	plan.DockerSocketEnabled = types.BoolValue(site.DockerSocketEnabled)
	// newt_id and newt_secret are write-once; UseStateForUnknown preserves them in plan.

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SiteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SiteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteSite(ctx, int(state.ID.ValueInt64()))
	if err != nil {
		resp.Diagnostics.AddError("Failed to delete site", err.Error())
		return
	}
}

func (r *SiteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", fmt.Sprintf("Cannot parse site ID %q as integer", req.ID))
		return
	}

	site, err := r.client.GetSite(ctx, int(id))
	if err != nil {
		resp.Diagnostics.AddError("Failed to import site", err.Error())
		return
	}

	newtID := types.StringNull()
	if site.NewtID != "" {
		newtID = types.StringValue(site.NewtID)
	}

	state := SiteResourceModel{
		ID:                  types.Int64Value(int64(site.SiteID)),
		NiceID:              types.StringValue(site.NiceID),
		Name:                types.StringValue(site.Name),
		Type:                types.StringValue(site.Type),
		Online:              types.BoolValue(site.Online),
		Address:             types.StringValue(site.Address),
		NewtID:              newtID,
		NewtSecret:          types.StringNull(),
		DockerSocketEnabled: types.BoolValue(site.DockerSocketEnabled),
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
