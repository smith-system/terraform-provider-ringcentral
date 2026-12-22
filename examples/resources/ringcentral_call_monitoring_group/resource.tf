data "ringcentral_extensions" "users" {
  types    = ["User"]
  statuses = ["Enabled"]
}

locals {
  supervisors = ["101"]
  agents      = ["102", "103"]
}

resource "ringcentral_call_monitoring_group" "support" {
  name = "Support Coaching"

  members = [
    for e in data.ringcentral_extensions.users.extensions : {
      extension_id = e.id
      permissions  = contains(local.supervisors, e.extension_number) ? ["Monitoring"] : ["Monitored"]
    }
    if contains(concat(local.supervisors, local.agents), e.extension_number)
  ]
}
