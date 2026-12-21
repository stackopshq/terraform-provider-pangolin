data "pangolin_role_client_settings" "members" {
  role_id = 2
}

output "split_dns_domains" {
  value = data.pangolin_role_client_settings.members.match_domains
}
