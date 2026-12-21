# Adopts the existing extension 1002 and keeps these settings in place.
resource "ringcentral_extension" "jordan" {
  id         = "1002"
  first_name = "Jordan"
  last_name  = "Lake"
  email      = "jordan.lake@example.com"
  job_title  = "Support Lead"
  department = "Support"
  status     = "Enabled"
}
