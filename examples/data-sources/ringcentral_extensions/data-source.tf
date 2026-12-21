data "ringcentral_extensions" "active_users" {
  types    = ["User"]
  statuses = ["Enabled"]
}

locals {
  extension_id_by_number = {
    for e in data.ringcentral_extensions.active_users.extensions : e.extension_number => e.id
  }
}
