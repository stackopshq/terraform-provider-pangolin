resource "pangolin_site" "example" {
  name = "paris-01"
}

output "example_newt_id" {
  value = pangolin_site.example.newt_id
}

output "example_newt_secret" {
  value     = pangolin_site.example.newt_secret
  sensitive = true
}

# Pre-configure the site ID and Newt credentials (for example from a secret
# manager) so the Newt connector can be configured ahead of time.
resource "pangolin_site" "preprovisioned" {
  name        = "lyon-01"
  nice_id     = "lyon-01"
  newt_id     = var.lyon_newt_id
  newt_secret = var.lyon_newt_secret
}
