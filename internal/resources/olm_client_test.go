package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func olmClientPlanAndState(t *testing.T, r *OLMClientResource, planModel, stateModel OLMClientResourceModel) (tfsdk.Plan, tfsdk.State) {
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

func TestOLMClientResourceCreate_Credentials(t *testing.T) {
	cases := []struct {
		name       string
		planOlmID  types.String
		planSecret types.String
		wantOlmID  string
		wantSecret string
	}{
		{
			name:       "defaults when unset",
			planOlmID:  types.StringUnknown(),
			planSecret: types.StringUnknown(),
			wantOlmID:  "default-olm-id",
			wantSecret: "default-olm-secret",
		},
		{
			name:       "custom olm_id and secret override defaults",
			planOlmID:  types.StringValue("custom-olm-id"),
			planSecret: types.StringValue("custom-olm-secret"),
			wantOlmID:  "custom-olm-id",
			wantSecret: "custom-olm-secret",
		},
		{
			name:       "partial override keeps default secret",
			planOlmID:  types.StringValue("custom-olm-id"),
			planSecret: types.StringUnknown(),
			wantOlmID:  "custom-olm-id",
			wantSecret: "default-olm-secret",
		},
		{
			name:       "partial override keeps default olm_id",
			planOlmID:  types.StringUnknown(),
			planSecret: types.StringValue("custom-olm-secret"),
			wantOlmID:  "default-olm-id",
			wantSecret: "custom-olm-secret",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotCreate map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case req.Method == http.MethodGet && req.URL.Path == "/v1/org/org1/pick-client-defaults":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusOK,
						"data": map[string]any{
							"olmId":     "default-olm-id",
							"olmSecret": "default-olm-secret",
							"subnet":    "10.0.0.10",
						},
					})
				case req.Method == http.MethodPut && req.URL.Path == "/v1/org/org1/client":
					if err := json.NewDecoder(req.Body).Decode(&gotCreate); err != nil {
						t.Errorf("decode: %v", err)
						http.Error(w, "bad body", http.StatusBadRequest)
						return
					}
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusCreated,
						"data": map[string]any{
							"clientId": 11,
							"niceId":   "client-11",
							"olmId":    tc.wantOlmID,
							"name":     "laptop-alice",
							"online":   false,
							"archived": false,
							"blocked":  false,
						},
					})
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
				}
			}))
			defer srv.Close()

			r := &OLMClientResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			plan, state := olmClientPlanAndState(t, r, OLMClientResourceModel{
				Name:     types.StringValue("laptop-alice"),
				OlmID:    tc.planOlmID,
				Secret:   tc.planSecret,
				Archived: types.BoolValue(false),
				Blocked:  types.BoolValue(false),
			}, OLMClientResourceModel{})

			var resp resource.CreateResponse
			resp.State = state
			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create diagnostics: %v", resp.Diagnostics)
			}

			if got := string(gotCreate["name"]); got != `"laptop-alice"` {
				t.Errorf("wire name = %s, want \"laptop-alice\"", got)
			}
			if got := string(gotCreate["type"]); got != `"olm"` {
				t.Errorf("wire type = %s, want \"olm\"", got)
			}
			if got := string(gotCreate["olmId"]); got != `"`+tc.wantOlmID+`"` {
				t.Errorf("wire olmId = %s, want %q", got, tc.wantOlmID)
			}
			if got := string(gotCreate["secret"]); got != `"`+tc.wantSecret+`"` {
				t.Errorf("wire secret = %s, want %q", got, tc.wantSecret)
			}
			if got := string(gotCreate["subnet"]); got != `"10.0.0.10"` {
				t.Errorf("wire subnet = %s, want 10.0.0.10", got)
			}

			var out OLMClientResourceModel
			if diags := resp.State.Get(context.Background(), &out); diags.HasError() {
				t.Fatalf("state.Get: %v", diags)
			}
			if out.OlmID.ValueString() != tc.wantOlmID {
				t.Errorf("state OlmID = %q, want %q", out.OlmID.ValueString(), tc.wantOlmID)
			}
			if out.Secret.ValueString() != tc.wantSecret {
				t.Errorf("state Secret = %q, want %q", out.Secret.ValueString(), tc.wantSecret)
			}
		})
	}
}

func TestOLMClientResource_ReadUpdateImport(t *testing.T) {
	var gotUpdate map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/v1/client/11":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"status":  http.StatusOK,
				"data": map[string]any{
					"clientId": 11,
					"niceId":   "client-11",
					"olmId":    "olm-from-api",
					"name":     "laptop-alice",
					"online":   true,
					"archived": false,
					"blocked":  false,
				},
			})
		case req.Method == http.MethodPost && req.URL.Path == "/v1/client/11":
			if err := json.NewDecoder(req.Body).Decode(&gotUpdate); err != nil {
				t.Errorf("decode: %v", err)
				http.Error(w, "bad body", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"status":  http.StatusOK,
				"data": map[string]any{
					"clientId": 11,
					"niceId":   "client-11",
					"olmId":    "olm-from-api",
					"name":     "laptop-renamed",
					"online":   true,
					"archived": false,
					"blocked":  false,
				},
			})
		default:
			t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	r := &OLMClientResource{
		client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
	}

	// Read refreshes olm_id and preserves secret.
	_, state := olmClientPlanAndState(t, r, OLMClientResourceModel{}, OLMClientResourceModel{
		ID:       types.Int64Value(11),
		OlmID:    types.StringValue("old-olm"),
		Secret:   types.StringValue("kept-secret"),
		Archived: types.BoolValue(false),
		Blocked:  types.BoolValue(false),
	})
	var readResp resource.ReadResponse
	readResp.State = state
	r.Read(context.Background(), resource.ReadRequest{State: state}, &readResp)
	if readResp.Diagnostics.HasError() {
		t.Fatalf("Read diagnostics: %v", readResp.Diagnostics)
	}
	var readOut OLMClientResourceModel
	if diags := readResp.State.Get(context.Background(), &readOut); diags.HasError() {
		t.Fatalf("read state.Get: %v", diags)
	}
	if readOut.OlmID.ValueString() != "olm-from-api" {
		t.Errorf("Read OlmID = %q, want \"olm-from-api\"", readOut.OlmID.ValueString())
	}
	if readOut.Secret.ValueString() != "kept-secret" {
		t.Errorf("Read Secret = %q, want \"kept-secret\"", readOut.Secret.ValueString())
	}

	// Update preserves olm_id and secret without sending them on the wire.
	planModel := readOut
	planModel.Name = types.StringValue("laptop-renamed")
	plan, curState := olmClientPlanAndState(t, r, planModel, readOut)
	var updResp resource.UpdateResponse
	updResp.State = curState
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: curState}, &updResp)
	if updResp.Diagnostics.HasError() {
		t.Fatalf("Update diagnostics: %v", updResp.Diagnostics)
	}
	if _, ok := gotUpdate["olmId"]; ok {
		t.Errorf("update payload must not send olmId")
	}
	if _, ok := gotUpdate["secret"]; ok {
		t.Errorf("update payload must not send secret")
	}
	var updOut OLMClientResourceModel
	if diags := updResp.State.Get(context.Background(), &updOut); diags.HasError() {
		t.Fatalf("update state.Get: %v", diags)
	}
	if updOut.OlmID.ValueString() != "olm-from-api" || updOut.Secret.ValueString() != "kept-secret" {
		t.Errorf("Update lost credentials: olm_id=%v secret=%v", updOut.OlmID, updOut.Secret)
	}

	// ImportState sets olm_id from API and secret to null.
	var sresp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sresp)
	impResp := resource.ImportStateResponse{State: tfsdk.State{Schema: sresp.Schema}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: "11"}, &impResp)
	if impResp.Diagnostics.HasError() {
		t.Fatalf("ImportState diagnostics: %v", impResp.Diagnostics)
	}
	var impOut OLMClientResourceModel
	if diags := impResp.State.Get(context.Background(), &impOut); diags.HasError() {
		t.Fatalf("import state.Get: %v", diags)
	}
	if impOut.OlmID.ValueString() != "olm-from-api" {
		t.Errorf("Import OlmID = %q, want \"olm-from-api\"", impOut.OlmID.ValueString())
	}
	if !impOut.Secret.IsNull() {
		t.Errorf("Import Secret = %v, want null", impOut.Secret)
	}
}

func runClientStringPlanModifiers(ctx context.Context, attr schema.StringAttribute, stateVal, configVal, planVal types.String) (types.String, bool) {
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

func TestOLMClientSchema_ValidatorsAndPlanModifiers(t *testing.T) {
	ctx := context.Background()
	r := &OLMClientResource{}
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)

	for _, name := range []string{"olm_id", "secret"} {
		attr := sresp.Schema.Attributes[name].(schema.StringAttribute)
		t.Run("validate/"+name+"/rejects empty", func(t *testing.T) {
			var vresp validator.StringResponse
			for _, v := range attr.Validators {
				v.ValidateString(ctx, validator.StringRequest{
					Path:        path.Root(name),
					ConfigValue: types.StringValue(""),
				}, &vresp)
			}
			if !vresp.Diagnostics.HasError() {
				t.Errorf("empty %s should fail validation", name)
			}
		})
		t.Run("validate/"+name+"/accepts non-empty", func(t *testing.T) {
			var vresp validator.StringResponse
			for _, v := range attr.Validators {
				v.ValidateString(ctx, validator.StringRequest{
					Path:        path.Root(name),
					ConfigValue: types.StringValue("val"),
				}, &vresp)
			}
			if vresp.Diagnostics.HasError() {
				t.Errorf("non-empty %s failed validation: %v", name, vresp.Diagnostics)
			}
		})
		t.Run("plan/"+name+"/unset preserves state without replace", func(t *testing.T) {
			got, replace := runClientStringPlanModifiers(ctx, attr, types.StringValue("c1"), types.StringNull(), types.StringUnknown())
			if replace {
				t.Errorf("unset %s should not replace", name)
			}
			if got.ValueString() != "c1" {
				t.Errorf("plan = %v, want c1", got)
			}
		})
		t.Run("plan/"+name+"/null state after import stays null without replace when unset", func(t *testing.T) {
			got, replace := runClientStringPlanModifiers(ctx, attr, types.StringNull(), types.StringNull(), types.StringUnknown())
			if replace {
				t.Errorf("unset %s after import should not replace", name)
			}
			if !got.IsNull() {
				t.Errorf("plan = %v, want null", got)
			}
		})
		t.Run("plan/"+name+"/changed config requires replace", func(t *testing.T) {
			_, replace := runClientStringPlanModifiers(ctx, attr, types.StringValue("c1"), types.StringValue("c2"), types.StringValue("c2"))
			if !replace {
				t.Errorf("changing %s should require replace", name)
			}
		})
		t.Run("plan/"+name+"/unknown config requires replace", func(t *testing.T) {
			_, replace := runClientStringPlanModifiers(ctx, attr, types.StringValue("c1"), types.StringUnknown(), types.StringUnknown())
			if !replace {
				t.Errorf("unknown configured %s should require replace", name)
			}
		})
		t.Run("plan/"+name+"/unchanged config does not replace", func(t *testing.T) {
			_, replace := runClientStringPlanModifiers(ctx, attr, types.StringValue("c1"), types.StringValue("c1"), types.StringValue("c1"))
			if replace {
				t.Errorf("unchanged %s should not replace", name)
			}
		})
	}
}
