package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stackopshq/terraform-provider-pangolin/internal/client"
)

// -----------------------------------------------------------------------------
// hydrateSiteResourceState: wire -> state
// -----------------------------------------------------------------------------

func TestHydrateSiteResourceState_HTTPMode_ListResponse(t *testing.T) {
	// GET /org/{org}/site-resources (LIST) shape: carries SiteIDs, the
	// scalars are all populated. HTTP mode also fills scheme /
	// domainId / subdomain / fullDomain / destinationPort.
	siteRes := &client.SiteResource{
		SiteResourceID:   17,
		OrgID:            "org1",
		NiceID:           "nice-17",
		Name:             "http-svc",
		Mode:             "http",
		Destination:      "backend.local",
		Alias:            "",
		TCPPortRange:     "443,80",
		UDPPortRange:     "",
		DisableICMP:      true,
		AuthDaemonPort:   0,
		AuthDaemonMode:   "site",
		PamMode:          "",
		Enabled:          true,
		SSL:              true,
		NetworkID:        3,
		Scheme:           strPtr("https"),
		ProxyPort:        intPtr(8443),
		DestinationPort:  intPtr(8080),
		AliasAddress:     nil,
		DomainID:         strPtr("dom-1"),
		Subdomain:        strPtr("api"),
		FullDomain:       strPtr("api.example.com"),
		DefaultNetworkID: intPtr(2),
		SiteIDs:          []int{5, 6},
	}
	m := SitePrivateResourceModel{}
	hydrateSiteResourceState(&m, siteRes)

	if got := m.NiceID.ValueString(); got != "nice-17" {
		t.Errorf("NiceID = %q", got)
	}
	if got := m.Name.ValueString(); got != "http-svc" {
		t.Errorf("Name = %q", got)
	}
	if got := m.Mode.ValueString(); got != "http" {
		t.Errorf("Mode = %q", got)
	}
	if got := m.Destination.ValueString(); got != "backend.local" {
		t.Errorf("Destination = %q", got)
	}
	if got := m.Alias.ValueString(); got != "" {
		t.Errorf("Alias = %q, want empty", got)
	}
	if got := m.TCPPortRange.ValueString(); got != "443,80" {
		t.Errorf("TCPPortRange = %q", got)
	}
	if !m.DisableICMP.ValueBool() {
		t.Errorf("DisableICMP expected true")
	}
	if !m.Enabled.ValueBool() || !m.SSL.ValueBool() {
		t.Errorf("Enabled/SSL expected true")
	}
	if got := m.NetworkID.ValueInt64(); got != 3 {
		t.Errorf("NetworkID = %d", got)
	}
	if got := m.DefaultNetworkID.ValueInt64(); got != 2 {
		t.Errorf("DefaultNetworkID = %d", got)
	}
	// SiteID derived from SiteIDs[0].
	if got := m.SiteID.ValueInt64(); got != 5 {
		t.Errorf("SiteID = %d, want 5 (SiteIDs[0])", got)
	}
	if got := m.Scheme.ValueString(); got != "https" {
		t.Errorf("Scheme = %q", got)
	}
	if !m.AliasAddress.IsNull() {
		t.Errorf("AliasAddress expected null")
	}
	if got := m.DomainID.ValueString(); got != "dom-1" {
		t.Errorf("DomainID = %q", got)
	}
	if got := m.Subdomain.ValueString(); got != "api" {
		t.Errorf("Subdomain = %q", got)
	}
	if got := m.FullDomain.ValueString(); got != "api.example.com" {
		t.Errorf("FullDomain = %q", got)
	}
	if got := m.ProxyPort.ValueInt64(); got != 8443 {
		t.Errorf("ProxyPort = %d", got)
	}
	if got := m.DestinationPort.ValueInt64(); got != 8080 {
		t.Errorf("DestinationPort = %d", got)
	}
	if !m.PamMode.IsNull() {
		t.Errorf("PamMode expected null (empty on wire)")
	}
}

func TestHydrateSiteResourceState_L4Mode_CreateResponse(t *testing.T) {
	// CREATE / UPDATE shape: no SiteIDs slice, so state.SiteID stays
	// at its plan value (we simulate a plan-populated value here).
	siteRes := &client.SiteResource{
		SiteResourceID: 42,
		OrgID:          "org1",
		NiceID:         "nice-42",
		Name:           "tcp-svc",
		Mode:           "cidr",
		Destination:    "10.0.0.0/24",
		Alias:          "svc.internal",
		TCPPortRange:   "8000-8100",
		UDPPortRange:   "",
		DisableICMP:    false,
		AuthDaemonPort: 9000,
		AuthDaemonMode: "remote",
		PamMode:        "push",
		Enabled:        true,
		SSL:            false,
		NetworkID:      3,
	}
	// SiteID = 77 comes from the plan; hydrate must NOT overwrite it
	// when the response has no SiteIDs.
	m := SitePrivateResourceModel{SiteID: types.Int64Value(77)}
	hydrateSiteResourceState(&m, siteRes)

	if got := m.SiteID.ValueInt64(); got != 77 {
		t.Errorf("SiteID overwritten: got %d, want 77 (preserved from plan)", got)
	}
	if got := m.Mode.ValueString(); got != "cidr" {
		t.Errorf("Mode = %q", got)
	}
	if got := m.Alias.ValueString(); got != "svc.internal" {
		t.Errorf("Alias = %q", got)
	}
	if got := m.TCPPortRange.ValueString(); got != "8000-8100" {
		t.Errorf("TCPPortRange = %q", got)
	}
	if got := m.PamMode.ValueString(); got != "push" {
		t.Errorf("PamMode = %q", got)
	}
	if got := m.AuthDaemonMode.ValueString(); got != "remote" {
		t.Errorf("AuthDaemonMode = %q", got)
	}
	if got := m.AuthDaemonPort.ValueInt64(); got != 9000 {
		t.Errorf("AuthDaemonPort = %d", got)
	}
	// L4 mode leaves http-specific fields null.
	if !m.Scheme.IsNull() {
		t.Errorf("Scheme expected null for cidr mode")
	}
	if !m.DomainID.IsNull() || !m.Subdomain.IsNull() || !m.FullDomain.IsNull() {
		t.Errorf("HTTP-only fields expected null for cidr mode")
	}
	if !m.ProxyPort.IsNull() {
		t.Errorf("ProxyPort expected null")
	}
	if !m.DestinationPort.IsNull() {
		t.Errorf("DestinationPort expected null")
	}
	if !m.DefaultNetworkID.IsNull() {
		t.Errorf("DefaultNetworkID expected null")
	}
	if !m.AliasAddress.IsNull() {
		t.Errorf("AliasAddress expected null")
	}
}

func TestHydrateSiteResourceState_HostMode_AllNullPointers(t *testing.T) {
	// Pre-1.19 or minimal `host` mode payload: every optional pointer
	// is nil on the wire. State must surface those as TF null.
	siteRes := &client.SiteResource{
		SiteResourceID: 3,
		NiceID:         "nice-3",
		Name:           "host-svc",
		Mode:           "host",
		Destination:    "host.internal",
		Alias:          "svc",
		Enabled:        true,
	}
	m := SitePrivateResourceModel{}
	hydrateSiteResourceState(&m, siteRes)
	for name, v := range map[string]bool{
		"Scheme":           m.Scheme.IsNull(),
		"AliasAddress":     m.AliasAddress.IsNull(),
		"DomainID":         m.DomainID.IsNull(),
		"Subdomain":        m.Subdomain.IsNull(),
		"FullDomain":       m.FullDomain.IsNull(),
		"ProxyPort":        m.ProxyPort.IsNull(),
		"DestinationPort":  m.DestinationPort.IsNull(),
		"DefaultNetworkID": m.DefaultNetworkID.IsNull(),
		"PamMode":          m.PamMode.IsNull(),
	} {
		if !v {
			t.Errorf("%s expected null", name)
		}
	}
}

// -----------------------------------------------------------------------------
// Round-trip via JSON to catch struct-tag drift between wire and Go.
// -----------------------------------------------------------------------------

func TestSiteResource_JSONRoundTrip(t *testing.T) {
	// Emulate a full LIST payload the way Pangolin emits it: notice
	// tcpPortRangeString / udpPortRangeString / disableIcmp / etc.
	raw := `{
		"siteResourceId": 17,
		"orgId": "org1",
		"niceId": "nice-17",
		"name": "http-svc",
		"mode": "http",
		"destination": "backend.local",
		"alias": "",
		"tcpPortRangeString": "443,80",
		"udpPortRangeString": "",
		"disableIcmp": true,
		"authDaemonPort": 0,
		"authDaemonMode": "site",
		"pamMode": "",
		"enabled": true,
		"ssl": true,
		"networkId": 3,
		"scheme": "https",
		"proxyPort": 8443,
		"destinationPort": 8080,
		"aliasAddress": null,
		"domainId": "dom-1",
		"subdomain": "api",
		"fullDomain": "api.example.com",
		"defaultNetworkId": 2,
		"siteIds": [5,6],
		"siteNames": ["a","b"],
		"siteNiceIds": ["s-a","s-b"],
		"siteAddresses": ["1.1.1.1","2.2.2.2"],
		"siteOnlines": [true,false]
	}`
	var sr client.SiteResource
	if err := json.Unmarshal([]byte(raw), &sr); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if sr.TCPPortRange != "443,80" {
		t.Errorf("TCPPortRange tag broken: %q", sr.TCPPortRange)
	}
	if sr.UDPPortRange != "" {
		t.Errorf("UDPPortRange tag broken: %q", sr.UDPPortRange)
	}
	if !sr.DisableICMP {
		t.Errorf("DisableICMP tag broken")
	}
	if len(sr.SiteIDs) != 2 || sr.SiteIDs[0] != 5 {
		t.Errorf("SiteIDs tag broken: %v", sr.SiteIDs)
	}

	m := SitePrivateResourceModel{}
	hydrateSiteResourceState(&m, &sr)
	if m.SiteID.ValueInt64() != 5 {
		t.Errorf("SiteID from list not derived: %d", m.SiteID.ValueInt64())
	}
	if m.Scheme.ValueString() != "https" {
		t.Errorf("Scheme lost across round-trip")
	}
	if m.FullDomain.ValueString() != "api.example.com" {
		t.Errorf("FullDomain lost across round-trip")
	}
}

func validateSiteResourceConfig(t *testing.T, mode, ssl tftypes.Value) int {
	t.Helper()
	ctx := context.Background()
	r := &SitePrivateResource{}
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)
	objType := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)

	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	vals["mode"] = mode
	vals["ssl"] = ssl

	req := resource.ValidateConfigRequest{
		Config: tfsdk.Config{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, vals)},
	}
	var resp resource.ValidateConfigResponse
	r.ValidateConfig(ctx, req, &resp)
	return resp.Diagnostics.ErrorsCount()
}

func TestSitePrivateResourceValidateConfig_SSLRequiresHTTPMode(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mode       tftypes.Value
		ssl        tftypes.Value
		wantErrors int
	}{
		{"http with ssl true", tftypes.NewValue(tftypes.String, "http"), tftypes.NewValue(tftypes.Bool, true), 0},
		{"http with ssl false", tftypes.NewValue(tftypes.String, "http"), tftypes.NewValue(tftypes.Bool, false), 0},
		{"http with ssl null", tftypes.NewValue(tftypes.String, "http"), tftypes.NewValue(tftypes.Bool, nil), 0},
		{"cidr with ssl null", tftypes.NewValue(tftypes.String, "cidr"), tftypes.NewValue(tftypes.Bool, nil), 0},
		{"host with ssl null", tftypes.NewValue(tftypes.String, "host"), tftypes.NewValue(tftypes.Bool, nil), 0},
		{"cidr with ssl true", tftypes.NewValue(tftypes.String, "cidr"), tftypes.NewValue(tftypes.Bool, true), 1},
		{"cidr with ssl false", tftypes.NewValue(tftypes.String, "cidr"), tftypes.NewValue(tftypes.Bool, false), 1},
		{"host with ssl true", tftypes.NewValue(tftypes.String, "host"), tftypes.NewValue(tftypes.Bool, true), 1},
		{"host with ssl false", tftypes.NewValue(tftypes.String, "host"), tftypes.NewValue(tftypes.Bool, false), 1},
		{"unknown mode with ssl true", tftypes.NewValue(tftypes.String, tftypes.UnknownValue), tftypes.NewValue(tftypes.Bool, true), 0},
		{"host with unknown ssl", tftypes.NewValue(tftypes.String, "host"), tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validateSiteResourceConfig(t, tc.mode, tc.ssl); got != tc.wantErrors {
				t.Errorf("ValidateConfig errors = %d, want %d", got, tc.wantErrors)
			}
		})
	}
}

func siteResourcePlan(t *testing.T, r *SitePrivateResource, m SitePrivateResourceModel) (tfsdk.Plan, tfsdk.State) {
	t.Helper()
	ctx := context.Background()
	var sresp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sresp)
	plan := tfsdk.Plan{Schema: sresp.Schema}
	if diags := plan.Set(ctx, &m); diags.HasError() {
		t.Fatalf("plan.Set: %v", diags)
	}
	state := tfsdk.State{Schema: sresp.Schema}
	return plan, state
}

func TestSitePrivateResourceCreate_SSL(t *testing.T) {
	cases := []struct {
		name      string
		mode      string
		planSSL   types.Bool
		serverSSL bool
		wantWire  string // "" means absent
		wantErr   bool
	}{
		{"http ssl false", "http", types.BoolValue(false), false, "false", false},
		{"http ssl true", "http", types.BoolValue(true), true, "true", false},
		{"http ssl unknown omits field", "http", types.BoolUnknown(), false, "", false},
		{"cidr omits ssl when unknown", "cidr", types.BoolUnknown(), false, "", false},
		{"host omits ssl when unknown", "host", types.BoolUnknown(), false, "", false},
		{"cidr rejects configured ssl at apply time", "cidr", types.BoolValue(true), false, "", true},
		{"host rejects configured ssl at apply time", "host", types.BoolValue(false), false, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			var gotBody map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				called = true
				if req.Method != http.MethodPut || req.URL.Path != "/v1/org/org1/site-resource" {
					t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
					return
				}
				if err := json.NewDecoder(req.Body).Decode(&gotBody); err != nil {
					t.Errorf("decode: %v", err)
					http.Error(w, "bad body", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"status":  http.StatusCreated,
					"data": map[string]any{
						"siteResourceId": 10,
						"niceId":         "nice-10",
						"name":           "svc",
						"mode":           tc.mode,
						"destination":    "10.0.0.1",
						"ssl":            tc.serverSSL,
						"enabled":        true,
					},
				})
			}))
			defer srv.Close()

			r := &SitePrivateResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			m := SitePrivateResourceModel{
				SiteID:         types.Int64Value(5),
				Name:           types.StringValue("svc"),
				Mode:           types.StringValue(tc.mode),
				Destination:    types.StringValue("10.0.0.1"),
				AuthDaemonMode: types.StringValue("site"),
				SSL:            tc.planSSL,
			}
			if tc.mode == "http" {
				m.DomainID = types.StringValue("dom-1")
				m.Subdomain = types.StringValue("svc")
				m.Scheme = types.StringValue("http")
				m.DestinationPort = types.Int64Value(8080)
			} else {
				m.Alias = types.StringValue("svc.internal")
			}

			plan, state := siteResourcePlan(t, r, m)

			var resp resource.CreateResponse
			resp.State = state
			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
			if tc.wantErr {
				if !resp.Diagnostics.HasError() {
					t.Fatalf("expected error diagnostic, got none")
				}
				if called {
					t.Errorf("API should not be called when Create rejects ssl on %s mode", tc.mode)
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create diagnostics: %v", resp.Diagnostics)
			}

			raw, present := gotBody["ssl"]
			if tc.wantWire == "" {
				if present {
					t.Errorf("wire ssl should be absent, got %s", raw)
				}
			} else if !present || string(raw) != tc.wantWire {
				t.Errorf("wire ssl = %q (present=%v), want %s", raw, present, tc.wantWire)
			}

			var out SitePrivateResourceModel
			if diags := resp.State.Get(context.Background(), &out); diags.HasError() {
				t.Fatalf("state.Get: %v", diags)
			}
			if out.SSL.ValueBool() != tc.serverSSL {
				t.Errorf("state SSL = %v, want %v", out.SSL.ValueBool(), tc.serverSSL)
			}
		})
	}
}

func TestSitePrivateResourceUpdate_SSL(t *testing.T) {
	cases := []struct {
		name         string
		mode         string
		planSSL      types.Bool
		serverSSL    bool
		wantWireSSL  string // "" means absent
		wantWireMode string // "" means absent
	}{
		{"http sets ssl false", "http", types.BoolValue(false), false, "false", `"http"`},
		{"http sets ssl true", "http", types.BoolValue(true), true, "true", `"http"`},
		{"http unknown ssl omits ssl but sends mode", "http", types.BoolUnknown(), false, "", `"http"`},
		{"http null ssl omits ssl but sends mode", "http", types.BoolNull(), false, "", `"http"`},
		{"cidr omits ssl and mode even when false in plan", "cidr", types.BoolValue(false), false, "", ""},
		{"host omits ssl and mode even when false in plan", "host", types.BoolValue(false), false, "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch req.Method {
				case http.MethodGet:
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusOK,
						"data":    map[string]any{},
					})
				case http.MethodPost:
					if req.URL.Path != "/v1/site-resource/10" {
						t.Errorf("unexpected path %s", req.URL.Path)
						http.Error(w, "unexpected path", http.StatusBadRequest)
						return
					}
					if err := json.NewDecoder(req.Body).Decode(&gotBody); err != nil {
						t.Errorf("decode: %v", err)
						http.Error(w, "bad body", http.StatusBadRequest)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"status":  http.StatusOK,
						"data": map[string]any{
							"siteResourceId": 10,
							"niceId":         "nice-10",
							"name":           "svc",
							"mode":           tc.mode,
							"destination":    "10.0.0.1",
							"ssl":            tc.serverSSL,
							"enabled":        true,
						},
					})
				default:
					t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
					http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
				}
			}))
			defer srv.Close()

			r := &SitePrivateResource{
				client: &client.Client{BaseURL: srv.URL, APIKey: "k", OrgID: "org1", HTTPClient: srv.Client()},
			}
			m := SitePrivateResourceModel{
				ID:             types.Int64Value(10),
				SiteID:         types.Int64Value(5),
				Name:           types.StringValue("svc"),
				Mode:           types.StringValue(tc.mode),
				Destination:    types.StringValue("10.0.0.1"),
				AuthDaemonMode: types.StringValue("site"),
				SSL:            tc.planSSL,
			}
			if tc.mode == "http" {
				m.DomainID = types.StringValue("dom-1")
				m.Subdomain = types.StringValue("svc")
				m.Scheme = types.StringValue("http")
				m.DestinationPort = types.Int64Value(8080)
			} else {
				m.Alias = types.StringValue("svc.internal")
			}

			plan, state := siteResourcePlan(t, r, m)

			var resp resource.UpdateResponse
			resp.State = state
			r.Update(context.Background(), resource.UpdateRequest{Plan: plan}, &resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update diagnostics: %v", resp.Diagnostics)
			}

			rawSSL, hasSSL := gotBody["ssl"]
			if tc.wantWireSSL == "" {
				if hasSSL {
					t.Errorf("wire ssl should be absent, got %s", rawSSL)
				}
			} else if !hasSSL || string(rawSSL) != tc.wantWireSSL {
				t.Errorf("wire ssl = %q (present=%v), want %s", rawSSL, hasSSL, tc.wantWireSSL)
			}

			rawMode, hasMode := gotBody["mode"]
			if tc.wantWireMode == "" {
				if hasMode {
					t.Errorf("wire mode should be absent, got %s", rawMode)
				}
			} else if !hasMode || string(rawMode) != tc.wantWireMode {
				t.Errorf("wire mode = %q (present=%v), want %s", rawMode, hasMode, tc.wantWireMode)
			}

			var out SitePrivateResourceModel
			if diags := resp.State.Get(context.Background(), &out); diags.HasError() {
				t.Fatalf("state.Get: %v", diags)
			}
			if out.SSL.ValueBool() != tc.serverSSL {
				t.Errorf("state SSL = %v, want %v", out.SSL.ValueBool(), tc.serverSSL)
			}
		})
	}
}
