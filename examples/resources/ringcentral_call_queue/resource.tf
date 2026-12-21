data "ringcentral_extensions" "users" {
  types    = ["User"]
  statuses = ["Enabled"]
}

locals {
  support_agents = ["101", "102", "103"]
}

resource "ringcentral_call_queue" "support" {
  name                   = "Support"
  extension_number       = "200"
  email                  = "support@example.com"
  editable_member_status = true
  alert_timer            = 30

  member_extension_ids = [
    for e in data.ringcentral_extensions.users.extensions : e.id
    if contains(local.support_agents, e.extension_number)
  ]

  service_level_settings = {
    sla_goal              = 80
    sla_threshold_seconds = 20
  }
}
