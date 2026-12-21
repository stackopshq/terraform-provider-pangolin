# Push internal DNS servers to every client of the role's members and
# resolve only the internal domains through them (split DNS).
resource "pangolin_role_client_settings" "members" {
  role_id       = pangolin_role.members.id
  override_dns  = true
  tunnel_dns    = true
  primary_dns   = "10.0.0.53"
  secondary_dns = "10.0.0.54"
  match_domains = ["corp.example.com", "*.int.example.com"]
}
