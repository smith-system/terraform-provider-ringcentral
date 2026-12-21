data "ringcentral_sites" "this" {}

locals {
  site_id_by_name = { for s in data.ringcentral_sites.this.sites : s.name => s.id }
}
