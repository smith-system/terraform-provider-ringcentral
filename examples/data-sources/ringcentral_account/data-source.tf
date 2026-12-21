data "ringcentral_account" "this" {}

output "main_number" {
  value = data.ringcentral_account.this.main_number
}
