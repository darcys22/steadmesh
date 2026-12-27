variable "component" {
  description = "One independently managed Steadmesh role."
  type        = string
  validation {
    condition     = contains(["board", "tasks", "memory", "messages", "delegation", "slack", "human-chat"], var.component)
    error_message = "component must be board, tasks, memory, messages, delegation, slack or human-chat."
  }
}

variable "namespace" {
  description = "Existing Steadmesh core namespace. This module does not create or own it."
  type        = string
}

variable "database_secret" {
  description = "Name of the existing Secret containing the core database URL. No secret value is read into this module's state."
  type        = string
  default     = "steadmesh-db"
}

variable "database_secret_key" {
  description = "Key in database_secret containing the connection URL."
  type        = string
  default     = "url"
}

variable "image_registry" {
  description = "Registry and path prefix of the Steadmesh images, matching core."
  type        = string
  default     = "ghcr.io/darcys22/steadmesh"
}

variable "image_tag" {
  description = "Platform image release tag, matching the core's deployed version."
  type        = string
}

variable "replicas" {
  description = "Set to zero to pause this role without changing its stable endpoint or stored data. Channel adapters allow only zero or one replica."
  type        = number
  default     = 1
  validation {
    condition     = var.replicas >= 0 && floor(var.replicas) == var.replicas
    error_message = "replicas must be a non-negative integer."
  }
}

variable "credential_refresh_interval" {
  description = "Connection-secret refresh period for channel adapter roles."
  type        = string
  default     = "60s"
}

variable "credential_grace" {
  description = "Grace period for a rejected credential replacement."
  type        = string
  default     = "10m"
}

variable "credential_max_stale" {
  description = "Maximum time to use a credential when its secret cannot be read."
  type        = string
  default     = "24h"
}

variable "vault" {
  description = "Optional Vault connection for a channel adapter. Configure the Vault Kubernetes auth role to trust this component's own ServiceAccount. Never include secrets here."
  type = object({
    address  = string
    role     = string
    mount    = optional(string, "secret")
    jwt_path = optional(string, "/var/run/secrets/kubernetes.io/serviceaccount/token")
  })
  default = null
}

variable "resources" {
  description = "Container resource requests and limits."
  type = object({
    requests = map(string)
    limits   = map(string)
  })
  default = {
    requests = { cpu = "50m", memory = "64Mi" }
    limits   = { cpu = "2", memory = "512Mi" }
  }
}

variable "image_pull_policy" {
  description = "Kubernetes image pull policy."
  type        = string
  default     = "IfNotPresent"
}
