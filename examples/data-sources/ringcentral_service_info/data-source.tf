data "ringcentral_service_info" "this" {}

output "plan" {
  value = data.ringcentral_service_info.this.service_plan_name
}

output "sms_enabled" {
  value = data.ringcentral_service_info.this.features["SMS"]
}
