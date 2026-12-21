package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
)

func TestRoleClientSettingsRoundTrip(t *testing.T) {
	ctx := context.Background()
	domains, _ := types.SetValueFrom(ctx, types.StringType, []string{"corp.example.com", "*.int.example.com"})
	plan := RoleClientSettingsModel{
		RoleID:                  types.Int64Value(7),
		Enabled:                 types.BoolValue(true),
		OverrideDNS:             types.BoolValue(true),
		TunnelDNS:               types.BoolNull(),
		PrimaryDNS:              types.StringValue("10.0.0.53"),
		SecondaryDNS:            types.StringNull(),
		MatchDomains:            domains,
		MTU:                     types.Int64Value(1380),
		ExitNodeSiteResourceID:  types.Int64Null(),
		ExitNodeLocked:          types.BoolValue(false),
		ExitNodeTakesPrecedence: types.BoolNull(),
		PreferLocalRoutes:       types.BoolValue(false),
	}

	s, diags := roleClientSettingsFromModel(ctx, plan)
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if !s.Enabled || *s.PrimaryDNS != "10.0.0.53" || *s.MTU != 1380 || len(s.MatchDomains) != 2 {
		t.Errorf("body = %+v", s)
	}
	if s.TunnelDNS != nil || s.SecondaryDNS != nil || s.ExitNodeSiteResourceID != nil {
		t.Errorf("null attributes must be sent as null: %+v", s)
	}
	if s.PreferLocalRoutes == nil || *s.PreferLocalRoutes {
		t.Errorf("an explicit false must be sent as false, got %v", s.PreferLocalRoutes)
	}

	m, diags := roleClientSettingsToModel(ctx, 7, s)
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if !m.MatchDomains.Equal(plan.MatchDomains) || !m.MTU.Equal(plan.MTU) || !m.TunnelDNS.IsNull() || !m.PreferLocalRoutes.Equal(plan.PreferLocalRoutes) {
		t.Errorf("state = %+v, want %+v", m, plan)
	}
}

// A role without settings reads back as the server defaults, and an empty
// domain list maps to null, matching an omitted attribute.
func TestRoleClientSettingsToModel_Defaults(t *testing.T) {
	m, diags := roleClientSettingsToModel(context.Background(), 4, &client.RoleClientSettings{MatchDomains: []string{}})
	if diags.HasError() {
		t.Fatalf("diags: %v", diags)
	}
	if m.Enabled.ValueBool() || m.ExitNodeLocked.ValueBool() || !m.MatchDomains.IsNull() || !m.PrimaryDNS.IsNull() || !m.MTU.IsNull() {
		t.Errorf("state = %+v", m)
	}
	if m.RoleID.ValueInt64() != 4 {
		t.Errorf("RoleID = %d", m.RoleID.ValueInt64())
	}
}

func TestRoleClientSettingsValidateConfig_LockNeedsExitNode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		locked   *bool
		exitNode *int64
		errors   int
	}{
		{"locked without exit node", boolPtr(true), nil, 1},
		{"locked with exit node", boolPtr(true), int64Ptr(3), 0},
		{"unlocked", boolPtr(false), nil, 0},
		{"unset", nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r := &RoleClientSettingsResource{}
			var sresp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &sresp)
			objType := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			vals := map[string]tftypes.Value{}
			for name, typ := range objType.AttributeTypes {
				vals[name] = tftypes.NewValue(typ, nil)
			}
			if tc.locked != nil {
				vals["exit_node_locked"] = tftypes.NewValue(tftypes.Bool, *tc.locked)
			}
			if tc.exitNode != nil {
				vals["exit_node_site_resource_id"] = tftypes.NewValue(tftypes.Number, *tc.exitNode)
			}
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, vals)}}
			var resp resource.ValidateConfigResponse
			r.ValidateConfig(ctx, req, &resp)
			if got := resp.Diagnostics.ErrorsCount(); got != tc.errors {
				t.Errorf("errors = %d, want %d: %v", got, tc.errors, resp.Diagnostics)
			}
		})
	}
}

func int64Ptr(i int64) *int64 { return &i }
