# Gives one user the standard role 1 and a custom role, and takes every other role away.
resource "ringcentral_extension_roles" "casey" {
  extension_id = ringcentral_user.casey.id
  role_ids     = ["1", ringcentral_user_role.auditor.id]
}
