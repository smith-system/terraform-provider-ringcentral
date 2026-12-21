data "ringcentral_ivr_menus" "this" {}

output "menus" {
  value = { for m in data.ringcentral_ivr_menus.this.ivr_menus : m.extension_number => m.name }
}
