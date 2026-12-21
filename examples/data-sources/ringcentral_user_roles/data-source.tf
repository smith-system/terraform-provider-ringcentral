data "ringcentral_user_roles" "custom" {
  custom_only = true
}

output "custom_roles" {
  value = data.ringcentral_user_roles.custom.roles[*].display_name
}
