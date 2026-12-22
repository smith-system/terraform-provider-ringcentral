data "ringcentral_extensions" "paging" {
  types = ["PagingOnly"]
}

data "ringcentral_extensions" "users" {
  types    = ["User"]
  statuses = ["Enabled"]
}

locals {
  warehouse_group = one([
    for e in data.ringcentral_extensions.paging.extensions : e.id
    if e.name == "Warehouse Paging"
  ])
}

resource "ringcentral_paging_group_members" "warehouse" {
  paging_group_id = local.warehouse_group

  user_ids = [
    for e in data.ringcentral_extensions.users.extensions : e.id
    if contains(["101", "102"], e.extension_number)
  ]

  device_ids = ["8001", "8002"]
}
