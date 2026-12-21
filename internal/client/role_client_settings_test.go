package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"sort"
	"testing"
)

// The update route takes a strict body: every key must be present, unset
// values as null.
func TestSetRoleClientSettings_SendsEveryKey(t *testing.T) {
	var gotPath, gotMethod string
	var body map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		writeEnvelope(t, w, http.StatusOK, nil)
	})

	dns := "10.0.0.53"
	if err := c.SetRoleClientSettings(context.Background(), 7, &RoleClientSettings{Enabled: true, PrimaryDNS: &dns}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/role/7/client-settings" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}

	keys := make([]string, 0, len(body))
	for k := range body {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"enabled", "exitNodeLocked", "exitNodeSiteResourceId", "exitNodeTakesPrecedence", "matchDomains", "mtu", "overrideDns", "preferLocalRoutes", "primaryDns", "secondaryDns", "tunnelDns"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
	if body["enabled"] != true || body["primaryDns"] != dns || body["exitNodeLocked"] != false {
		t.Errorf("body = %v", body)
	}
	for _, k := range []string{"matchDomains", "mtu", "secondaryDns", "exitNodeSiteResourceId"} {
		if body[k] != nil {
			t.Errorf("%s = %v, want null", k, body[k])
		}
	}
}

func TestGetRoleClientSettings_DropsDuplicateDomains(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/role/4/client-settings" {
			t.Errorf("path = %s", r.URL.Path)
		}
		writeEnvelope(t, w, http.StatusOK, map[string]any{
			"enabled": true, "overrideDns": true, "mtu": 1380, "exitNodeSiteResourceId": 3, "exitNodeLocked": true,
			"matchDomains": []string{"*.int.example.com", "corp.example.com", "*.int.example.com"},
		})
	})

	s, err := c.GetRoleClientSettings(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || s.OverrideDNS == nil || !*s.OverrideDNS || s.MTU == nil || *s.MTU != 1380 || s.ExitNodeSiteResourceID == nil || *s.ExitNodeSiteResourceID != 3 {
		t.Errorf("settings = %+v", s)
	}
	if want := []string{"*.int.example.com", "corp.example.com"}; !reflect.DeepEqual(s.MatchDomains, want) {
		t.Errorf("MatchDomains = %v, want %v", s.MatchDomains, want)
	}
	if s.TunnelDNS != nil || s.PrimaryDNS != nil {
		t.Errorf("unset values should stay nil: %+v", s)
	}
}
