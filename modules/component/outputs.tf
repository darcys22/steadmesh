output "name" {
  description = "The stable name of this component's Deployment and Service."
  value       = kubernetes_service_v1.component.metadata[0].name
}

output "endpoint" {
  description = "Private component RPC endpoint, used by core. Stays the same when replicas are zero."
  value       = "http://${kubernetes_service_v1.component.metadata[0].name}.${var.namespace}.svc:8080"
}

output "service_account" {
  description = "Component's own ServiceAccount, for optional Vault Kubernetes role configuration."
  value       = kubernetes_service_account_v1.component.metadata[0].name
}
