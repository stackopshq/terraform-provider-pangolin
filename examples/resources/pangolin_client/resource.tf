resource "pangolin_client" "example" {
  name = "laptop-alice"
}

# Temporarily block a client without deleting it (its secret stays valid).
resource "pangolin_client" "decommissioned" {
  name    = "laptop-bob"
  blocked = true
}

# Archive a retired client to keep audit history.
resource "pangolin_client" "retired" {
  name     = "laptop-old"
  archived = true
}

# Pre-configure OLM credentials (for example from a secret manager) so the
# OLM client can be configured ahead of time.
resource "pangolin_client" "preprovisioned" {
  name   = "workstation-01"
  olm_id = var.workstation_olm_id
  secret = var.workstation_secret
}
