resource "ringcentral_emergency_location" "riverside" {
  name = "Riverside Office"

  address = {
    street        = "200 Example Avenue"
    street2       = "Suite 300"
    city          = "Riverside"
    state         = "CA"
    zip           = "92501"
    country       = "United States"
    customer_name = "Example Company"
  }
}

output "riverside_address_status" {
  description = "Valid once RingCentral has checked the address."
  value       = ringcentral_emergency_location.riverside.address_status
}
