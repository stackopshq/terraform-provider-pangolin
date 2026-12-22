package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
)

// site.go has no extracted helper function - Create/Read/Update inline
// their model <-> wire mapping. These tests exercise that mapping by
// replaying the exact inline logic against fixture wire payloads, so
// regressions in either direction (schema drift or JSON tag drift) are
// still caught at the pkg level.

// buildSiteReadState reproduces the Read() codepath: given a
// *client.Site, return the model the resource layer would write to
// state on Read. Kept in the test file (not the resource) - it's the
// spec we assert against.
func buildSiteReadState(site *client.Site) SiteResourceModel {
	return SiteResourceModel{
		ID:                  types.Int64Value(int64(site.SiteID)),
		NiceID:              types.StringValue(site.NiceID),
		Name:                types.StringValue(site.Name),
		Type:                types.StringValue(site.Type),
		Online:              types.BoolValue(site.Online),
		Address:             types.StringValue(site.Address),
		DockerSocketEnabled: types.BoolValue(site.DockerSocketEnabled),
	}
}

func TestSite_JSONRoundTripThroughGetShape(t *testing.T) {
	// A rich GET /site/{id} payload (post-1.19: exposes exit-node,
	// wg keys, traffic counters). We only verify that the fields
	// the site resource cares about survive.
	raw := `{
		"siteId": 12,
		"niceId": "nice-12",
		"name": "prod",
		"type": "newt",
		"online": true,
		"address": "10.0.0.1/24",
		"dockerSocketEnabled": false,
		"orgId": "org1",
		"exitNodeId": 5,
		"pubKey": "abc",
		"subnet": "10.0.0.0/24",
		"megabytesIn": 12.3,
		"megabytesOut": 45.6,
		"lastBandwidthUpdate": "2026-01-01T00:00:00Z",
		"lastPing": 1700000000,
		"endpoint": "1.2.3.4:51820",
		"publicKey": "pubkey",
		"lastHolePunch": 1700000100,
		"listenPort": 51820,
		"status": "online",
		"newtId": "newt-abc"
	}`
	var s client.Site
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	m := buildSiteReadState(&s)
	if m.ID.ValueInt64() != 12 {
		t.Errorf("ID = %d", m.ID.ValueInt64())
	}
	if m.NiceID.ValueString() != "nice-12" {
		t.Errorf("NiceID = %q", m.NiceID.ValueString())
	}
	if m.Name.ValueString() != "prod" {
		t.Errorf("Name = %q", m.Name.ValueString())
	}
	if m.Type.ValueString() != "newt" {
		t.Errorf("Type = %q", m.Type.ValueString())
	}
	if !m.Online.ValueBool() {
		t.Errorf("Online expected true")
	}
	if m.Address.ValueString() != "10.0.0.1/24" {
		t.Errorf("Address = %q", m.Address.ValueString())
	}
	if m.DockerSocketEnabled.ValueBool() {
		t.Errorf("DockerSocketEnabled expected false (server said so)")
	}
}

func TestSite_MinimalCreateResponseShape(t *testing.T) {
	// CREATE /org/{org}/site response: only the seven CRUD keys, no
	// extended fields.
	raw := `{
		"siteId": 1,
		"niceId": "nice-1",
		"name": "s",
		"type": "newt",
		"online": false,
		"address": "10.0.0.2/24",
		"dockerSocketEnabled": true
	}`
	var s client.Site
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if s.ExitNodeID != nil {
		t.Errorf("ExitNodeID should be nil on create response")
	}
	m := buildSiteReadState(&s)
	if !m.DockerSocketEnabled.ValueBool() {
		t.Errorf("DockerSocketEnabled default expected true")
	}
	if m.Online.ValueBool() {
		t.Errorf("Online should be false on fresh site")
	}
}

// TestSite_ImportStateShapeHasNullNewtSecret checks the fallback import
// shape when GET /site/{id} omits newtId: newt_secret is always null
// (never returned by the API) and newt_id is null when absent. See
// TestSiteResourceReadAndImport_NewtID for full ImportState coverage.
func TestSite_ImportStateShapeHasNullNewtSecret(t *testing.T) {
	site := &client.Site{
		SiteID:              5,
		NiceID:              "nice-5",
		Name:                "imported",
		Type:                "newt",
		Online:              true,
		Address:             "10.0.0.5/24",
		DockerSocketEnabled: true,
	}
	// This is the exact state ImportState builds; assert the whole
	// shape (including the null-secret contract advertised in the
	// schema description).
	state := SiteResourceModel{
		ID:                  types.Int64Value(int64(site.SiteID)),
		NiceID:              types.StringValue(site.NiceID),
		Name:                types.StringValue(site.Name),
		Type:                types.StringValue(site.Type),
		Online:              types.BoolValue(site.Online),
		Address:             types.StringValue(site.Address),
		NewtID:              types.StringNull(),
		NewtSecret:          types.StringNull(),
		DockerSocketEnabled: types.BoolValue(site.DockerSocketEnabled),
	}
	if got := state.ID.ValueInt64(); got != int64(site.SiteID) {
		t.Errorf("ID = %d, want %d", got, site.SiteID)
	}
	if got := state.NiceID.ValueString(); got != site.NiceID {
		t.Errorf("NiceID = %q, want %q", got, site.NiceID)
	}
	if got := state.Name.ValueString(); got != site.Name {
		t.Errorf("Name = %q, want %q", got, site.Name)
	}
	if got := state.Type.ValueString(); got != site.Type {
		t.Errorf("Type = %q, want %q", got, site.Type)
	}
	if got := state.Online.ValueBool(); got != site.Online {
		t.Errorf("Online = %v, want %v", got, site.Online)
	}
	if got := state.Address.ValueString(); got != site.Address {
		t.Errorf("Address = %q, want %q", got, site.Address)
	}
	if got := state.DockerSocketEnabled.ValueBool(); got != site.DockerSocketEnabled {
		t.Errorf("DockerSocketEnabled = %v, want %v", got, site.DockerSocketEnabled)
	}
	if !state.NewtSecret.IsNull() {
		t.Errorf("post-import NewtSecret must be null")
	}
	if !state.NewtID.IsNull() {
		t.Errorf("post-import NewtID must be null")
	}
}

func TestSite_UpdateRequestJSONShape(t *testing.T) {
	// Update() builds a UpdateSiteRequest from the plan. Verify the
	// serialized JSON keys match what Pangolin accepts (name +
	// dockerSocketEnabled), no extra keys sneaking in.
	req := &client.UpdateSiteRequest{
		Name:                "renamed",
		DockerSocketEnabled: false,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// The wire key set is small and stable - use exact-match.
	if string(raw) != `{"name":"renamed","dockerSocketEnabled":false}` {
		t.Errorf("payload = %s", raw)
	}
}

func TestSite_UpdateRequestJSONShapeWithNiceID(t *testing.T) {
	req := &client.UpdateSiteRequest{
		Name:                "renamed",
		NiceID:              "custom-nice-id",
		DockerSocketEnabled: true,
	}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `{"name":"renamed","niceId":"custom-nice-id","dockerSocketEnabled":true}` {
		t.Errorf("payload = %s", raw)
	}
}

func sitePlanAndState(t *testing.T, r *SiteResource, planModel, stateModel SiteResourceModel) (tfsdk.Plan, tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)
	plan := tfsdk.Plan{Schema: sresp.Schema}
	if diags := plan.Set(ctx, &planModel); diags.HasError() {
		t.Fatalf("plan.Set: %v", diags)
	}
	state := tfsdk.State{Schema: sresp.Schema}
	if diags := state.Set(ctx, &stateModel); diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}
	return plan, state
}

func TestSiteResourceCreate_CredentialsAndNiceID(t *testing.T) {
	cases := []struct {
		name           string
		planNiceID     types.String
		planNewtID     types.String
		planNewtSecret types.String
		wantNiceIDWire string // "" means absent
		wantStateNice  string
		wantNewtID     string
		wantNewtSecret string
	}{
		{
			name:           "defaults when unset",
			planNiceID:     types.StringUnknown(),
			planNewtID:     types.StringUnknown(),
			planNewtSecret: types.StringUnknown(),
			wantNiceIDWire: "",
			wantStateNice:  "generated-nice-id",
			wantNewtID:     "default-newt-id",
			wantNewtSecret: "default-newt-secret",
		},
		{
			name:           "all configured values override defaults",
			planNiceID:     types.StringValue("custom-site"),
			planNewtID:     types.StringValue("custom-newt-id"),
			planNewtSecret: types.StringValue("custom-newt-secret"),
			wantNiceIDWire: `"custom-site"`,
			wantStateNice:  "custom-site",
			wantNewtID:     "custom-newt-id",
			wantNewtSecret: "custom-newt-secret",
		},
		{
			name:           "partial override keeps default secret",
			planNiceID:     types.StringUnknown(),
			planNewtID:     types.StringValue("custom-newt-id"),
			planNewtSecret: types.StringUnknown(),
			wantNiceIDWire: "",
			wantStateNice:  "generated-nice-id",
			wantNewtID:     "custom-newt-id",
			wantNewtSecret: "default-newt-secret",
		},
		{
			name:           "partial override keeps default newt_id",
			planNiceID:     types.StringUnknown(),
			planNewtID:     types.StringUnknown(),
			planNewtSecret: types.StringValue("custom-newt-secret"),
			wantNiceIDWire: "",
			wantStateNice:  "generated-nice-id",
			wantNewtID:     "default-newt-id",
			wantNewtSecret: "custom-newt-secret",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCreate map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/v1/org/org1/pick-site-defaults":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusOK,
						"data": map[string]any{
							"newtId":        "default-newt-id",
							"newtSecret":    "default-newt-secret",
							"clientAddress": "10.0.0.2",
						},
					})
				case req.Method == http.MethodPut && req.URL.Path == "/v1/org/org1/site":
					if err := json.NewDecoder(req.Body).Decode(&gotCreate); err != nil {
						t.Errorf("decode: %v", err)
						http.Error(w, "bad body", http.StatusBadRequest)
						return
					}
					respNiceID := "generated-nice-id"
					if raw, ok := gotCreate["niceId"]; ok {
						_ = json.Unmarshal(raw, &respNiceID)
					}
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusCreated,
						"data": map[string]any{
							"siteId":              7,
							"niceId":              respNiceID,
							"name":                "paris-01",
							"type":                "newt",
							"online":              false,
							"address":             "10.0.0.2",
							"dockerSocketEnabled": true,
						},
					})
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
				}
			}))
			defer srv.Close()

			r := &SiteResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			plan, state := sitePlanAndState(t, r, SiteResourceModel{
				Name:                types.StringValue("paris-01"),
				NiceID:              tc.planNiceID,
				NewtID:              tc.planNewtID,
				NewtSecret:          tc.planNewtSecret,
				DockerSocketEnabled: types.BoolValue(true),
			}, SiteResourceModel{})

			var resp resource.CreateResponse
			resp.State = state
			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create diagnostics: %v", resp.Diagnostics)
			}

			rawNice, hasNice := gotCreate["niceId"]
			if tc.wantNiceIDWire == "" {
				if hasNice {
					t.Errorf("niceId should be omitted, got %s", rawNice)
				}
			} else if !hasNice || string(rawNice) != tc.wantNiceIDWire {
				t.Errorf("niceId = %q (present=%v), want %s", rawNice, hasNice, tc.wantNiceIDWire)
			}
			if got := string(gotCreate["newtId"]); got != `"`+tc.wantNewtID+`"` {
				t.Errorf("wire newtId = %s, want %q", got, tc.wantNewtID)
			}
			if got := string(gotCreate["secret"]); got != `"`+tc.wantNewtSecret+`"` {
				t.Errorf("wire secret = %s, want %q", got, tc.wantNewtSecret)
			}
			if got := string(gotCreate["address"]); got != `"10.0.0.2"` {
				t.Errorf("wire address = %s, want 10.0.0.2", got)
			}

			var out SiteResourceModel
			if diags := resp.State.Get(context.Background(), &out); diags.HasError() {
				t.Fatalf("state.Get: %v", diags)
			}
			if out.NiceID.ValueString() != tc.wantStateNice {
				t.Errorf("state NiceID = %q, want %q", out.NiceID.ValueString(), tc.wantStateNice)
			}
			if out.NewtID.ValueString() != tc.wantNewtID {
				t.Errorf("state NewtID = %q, want %q", out.NewtID.ValueString(), tc.wantNewtID)
			}
			if out.NewtSecret.ValueString() != tc.wantNewtSecret {
				t.Errorf("state NewtSecret = %q, want %q", out.NewtSecret.ValueString(), tc.wantNewtSecret)
			}
		})
	}
}

func TestSiteResourceUpdate_NiceID(t *testing.T) {
	cases := []struct {
		name           string
		stateNiceID    string
		planNiceID     string
		wantNiceIDWire string // "" means absent
	}{
		{"unchanged nice_id is omitted", "paris-01", "paris-01", ""},
		{"changed nice_id is sent", "paris-01", "paris-02", `"paris-02"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotUpdate map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodPost || req.URL.Path != "/v1/site/7" {
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				if err := json.NewDecoder(req.Body).Decode(&gotUpdate); err != nil {
					t.Errorf("decode: %v", err)
					http.Error(w, "bad body", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"status":  http.StatusOK,
					"data": map[string]any{
						"siteId":              7,
						"niceId":              tc.planNiceID,
						"name":                "paris-renamed",
						"type":                "newt",
						"online":              true,
						"address":             "10.0.0.2",
						"dockerSocketEnabled": true,
					},
				})
			}))
			defer srv.Close()

			r := &SiteResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			planModel := SiteResourceModel{
				ID:                  types.Int64Value(7),
				NiceID:              types.StringValue(tc.planNiceID),
				Name:                types.StringValue("paris-renamed"),
				Type:                types.StringValue("newt"),
				Online:              types.BoolValue(true),
				Address:             types.StringValue("10.0.0.2"),
				NewtID:              types.StringValue("nid"),
				NewtSecret:          types.StringValue("nsec"),
				DockerSocketEnabled: types.BoolValue(true),
			}
			stateModel := planModel
			stateModel.NiceID = types.StringValue(tc.stateNiceID)
			stateModel.Name = types.StringValue("paris-01")

			plan, state := sitePlanAndState(t, r, planModel, stateModel)
			var resp resource.UpdateResponse
			resp.State = state
			r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update diagnostics: %v", resp.Diagnostics)
			}

			rawNice, hasNice := gotUpdate["niceId"]
			if tc.wantNiceIDWire == "" {
				if hasNice {
					t.Errorf("niceId should be omitted, got %s", rawNice)
				}
			} else if !hasNice || string(rawNice) != tc.wantNiceIDWire {
				t.Errorf("niceId = %q (present=%v), want %s", rawNice, hasNice, tc.wantNiceIDWire)
			}

			var out SiteResourceModel
			if diags := resp.State.Get(context.Background(), &out); diags.HasError() {
				t.Fatalf("state.Get: %v", diags)
			}
			if out.NiceID.ValueString() != tc.planNiceID {
				t.Errorf("state NiceID = %q, want %q", out.NiceID.ValueString(), tc.planNiceID)
			}
			if out.NewtID.ValueString() != "nid" {
				t.Errorf("state NewtID = %q, want \"nid\"", out.NewtID.ValueString())
			}
			if out.NewtSecret.ValueString() != "nsec" {
				t.Errorf("state NewtSecret = %q, want \"nsec\"", out.NewtSecret.ValueString())
			}
		})
	}
}

func TestSiteResourceReadAndImport_NewtID(t *testing.T) {
	cases := []struct {
		name           string
		serverNewtID   any // string or nil
		priorNewtID    types.String
		wantReadNewtID types.String
		wantImpNewtID  types.String
	}{
		{
			name:           "server returns newtId",
			serverNewtID:   "newt-from-api",
			priorNewtID:    types.StringValue("old-newt"),
			wantReadNewtID: types.StringValue("newt-from-api"),
			wantImpNewtID:  types.StringValue("newt-from-api"),
		},
		{
			name:           "server omits newtId",
			serverNewtID:   nil,
			priorNewtID:    types.StringValue("prior-newt"),
			wantReadNewtID: types.StringValue("prior-newt"),
			wantImpNewtID:  types.StringNull(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodGet || req.URL.Path != "/v1/site/5" {
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				payload := map[string]any{
					"siteId":              5,
					"niceId":              "nice-5",
					"name":                "imported",
					"type":                "newt",
					"online":              true,
					"address":             "10.0.0.5",
					"dockerSocketEnabled": true,
				}
				if tc.serverNewtID != nil {
					payload["newtId"] = tc.serverNewtID
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"status":  http.StatusOK,
					"data":    payload,
				})
			}))
			defer srv.Close()

			r := &SiteResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			_, state := sitePlanAndState(t, r, SiteResourceModel{}, SiteResourceModel{
				ID:         types.Int64Value(5),
				NewtID:     tc.priorNewtID,
				NewtSecret: types.StringValue("kept-secret"),
			})

			var readResp resource.ReadResponse
			readResp.State = state
			r.Read(context.Background(), resource.ReadRequest{State: state}, &readResp)
			if readResp.Diagnostics.HasError() {
				t.Fatalf("Read diagnostics: %v", readResp.Diagnostics)
			}
			var readOut SiteResourceModel
			if diags := readResp.State.Get(context.Background(), &readOut); diags.HasError() {
				t.Fatalf("read state.Get: %v", diags)
			}
			if !readOut.NewtID.Equal(tc.wantReadNewtID) {
				t.Errorf("Read NewtID = %v, want %v", readOut.NewtID, tc.wantReadNewtID)
			}
			if readOut.NewtSecret.ValueString() != "kept-secret" {
				t.Errorf("Read NewtSecret = %q, want \"kept-secret\"", readOut.NewtSecret.ValueString())
			}

			var sresp resource.SchemaResponse
			r.Schema(context.Background(), resource.SchemaRequest{}, &sresp)
			impResp := resource.ImportStateResponse{State: tfsdk.State{Schema: sresp.Schema}}
			r.ImportState(context.Background(), resource.ImportStateRequest{ID: "5"}, &impResp)
			if impResp.Diagnostics.HasError() {
				t.Fatalf("ImportState diagnostics: %v", impResp.Diagnostics)
			}
			var impOut SiteResourceModel
			if diags := impResp.State.Get(context.Background(), &impOut); diags.HasError() {
				t.Fatalf("import state.Get: %v", diags)
			}
			if !impOut.NewtID.Equal(tc.wantImpNewtID) {
				t.Errorf("Import NewtID = %v, want %v", impOut.NewtID, tc.wantImpNewtID)
			}
			if !impOut.NewtSecret.IsNull() {
				t.Errorf("Import NewtSecret = %v, want null", impOut.NewtSecret)
			}
		})
	}
}

func runStringPlanModifiers(ctx context.Context, attr schema.StringAttribute, stateVal, configVal, planVal types.String) (types.String, bool) {
	nonNullObj := tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})
	req := planmodifier.StringRequest{
		Path:        path.Root("attr"),
		State:       tfsdk.State{Raw: nonNullObj},
		Plan:        tfsdk.Plan{Raw: nonNullObj},
		StateValue:  stateVal,
		ConfigValue: configVal,
		PlanValue:   planVal,
	}
	resp := &planmodifier.StringResponse{PlanValue: planVal}
	for _, m := range attr.PlanModifiers {
		m.PlanModifyString(ctx, req, resp)
		req.PlanValue = resp.PlanValue
	}
	return resp.PlanValue, resp.RequiresReplace
}

func TestSiteSchema_ValidatorsAndPlanModifiers(t *testing.T) {
	ctx := context.Background()
	r := &SiteResource{}
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)

	// Validators
	for _, tc := range []struct {
		attr    string
		val     string
		wantErr bool
	}{
		{"nice_id", "", true},
		{"nice_id", "paris-01", false},
		{"nice_id", strings.Repeat("a", 256), true},
		{"newt_id", "", true},
		{"newt_id", "nid", false},
		{"newt_secret", "", true},
		{"newt_secret", "nsec", false},
	} {
		t.Run("validate/"+tc.attr+"/"+tc.val[:min(len(tc.val), 8)], func(t *testing.T) {
			attr := sresp.Schema.Attributes[tc.attr].(schema.StringAttribute)
			var vresp validator.StringResponse
			for _, v := range attr.Validators {
				v.ValidateString(ctx, validator.StringRequest{
					Path:        path.Root(tc.attr),
					ConfigValue: types.StringValue(tc.val),
				}, &vresp)
			}
			if vresp.Diagnostics.HasError() != tc.wantErr {
				t.Errorf("attr %s val len=%d: hasErr=%v, want %v (%v)", tc.attr, len(tc.val), vresp.Diagnostics.HasError(), tc.wantErr, vresp.Diagnostics)
			}
		})
	}

	// Plan modifiers
	niceAttr := sresp.Schema.Attributes["nice_id"].(schema.StringAttribute)
	if _, replace := runStringPlanModifiers(ctx, niceAttr, types.StringValue("old"), types.StringValue("new"), types.StringValue("new")); replace {
		t.Errorf("changing nice_id should not require replace")
	}

	for _, name := range []string{"newt_id", "newt_secret"} {
		attr := sresp.Schema.Attributes[name].(schema.StringAttribute)
		t.Run("plan/"+name+"/unset preserves state without replace", func(t *testing.T) {
			got, replace := runStringPlanModifiers(ctx, attr, types.StringValue("s1"), types.StringNull(), types.StringUnknown())
			if replace {
				t.Errorf("unset %s should not replace", name)
			}
			if got.ValueString() != "s1" {
				t.Errorf("plan = %v, want s1", got)
			}
		})
		t.Run("plan/"+name+"/changed config requires replace", func(t *testing.T) {
			_, replace := runStringPlanModifiers(ctx, attr, types.StringValue("s1"), types.StringValue("s2"), types.StringValue("s2"))
			if !replace {
				t.Errorf("changing %s should require replace", name)
			}
		})
		t.Run("plan/"+name+"/unknown config requires replace", func(t *testing.T) {
			_, replace := runStringPlanModifiers(ctx, attr, types.StringValue("s1"), types.StringUnknown(), types.StringUnknown())
			if !replace {
				t.Errorf("unknown configured %s should require replace", name)
			}
		})
		t.Run("plan/"+name+"/unchanged config does not replace", func(t *testing.T) {
			_, replace := runStringPlanModifiers(ctx, attr, types.StringValue("s1"), types.StringValue("s1"), types.StringValue("s1"))
			if replace {
				t.Errorf("unchanged %s should not replace", name)
			}
		})
	}
}
