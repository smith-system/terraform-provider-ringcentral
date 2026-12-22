# Callers waiting in the support queue can also be answered by members of the backup and night queues.
resource "ringcentral_call_queue_overflow" "support" {
  call_queue_id = ringcentral_call_queue.support.id
  overflow_queue_ids = [
    ringcentral_call_queue.backup.id,
    ringcentral_call_queue.night.id,
  ]
}
