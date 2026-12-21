resource "ringcentral_user_role" "call_auditor" {
  display_name = "Call Auditor"
  description  = "May read call logs and listen to recordings."

  permission_ids = [
    "ReadCallLog",
    "ReadCallRecordings",
  ]
}
