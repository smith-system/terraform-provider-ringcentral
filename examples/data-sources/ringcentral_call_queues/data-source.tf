data "ringcentral_call_queues" "this" {}

output "queue_names" {
  value = data.ringcentral_call_queues.this.call_queues[*].name
}
