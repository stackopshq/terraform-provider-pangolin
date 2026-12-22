# OLM clients import by numeric ID. Look it up via the pangolin_clients
# field on the org (or in the Pangolin web UI).
#
# Note: `secret` cannot be recovered from the Pangolin API after
# creation. After importing, it is set to null in state. Leave `secret`
# unset in HCL to keep the imported client in place (setting it forces
# replacement). Existing olm connectors keep working with their original
# secret.
terraform import pangolin_client.example <client_id>
