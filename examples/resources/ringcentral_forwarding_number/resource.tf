# A mobile phone that this user's calls can ring.
resource "ringcentral_forwarding_number" "avery_mobile" {
  extension_id = "1001"
  phone_number = "+15555550150"
  type         = "Mobile"
}

# A number with its own label.
resource "ringcentral_forwarding_number" "avery_warehouse" {
  extension_id = "1001"
  phone_number = "+15555550151"
  label        = "Warehouse"
}
