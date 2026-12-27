variable "steadmesh_version" {
  description = "Release to install, without the leading v (e.g. 0.1.0). Selects the chart version and, unless image_tag is set, the image tag."
  type        = string
}

variable "system_namespace" {
  description = "Control-plane namespace (created)."
  type        = string
  default     = "steadmesh-system"
}

variable "organisation_namespace" {
  description = "Namespace the organisation's seats run in (created)."
  type        = string
  default     = "steadmesh"
}

variable "enable_console" {
  description = "Deploy the read-only Steadmesh Console. Off by default."
  type        = bool
  default     = false
}

variable "enable_egress" {
  description = "Deploy the egress gateway, through which seats reach the hosts their access profiles allow (docs/sandbox.html). Off by default: seats then reach only the platform."
  type        = bool
  default     = false
}

variable "seat_retirement_grace" {
  description = "How long a seat removed from the organisation may wind down (finish its turn, save a handoff, hand over its work) before it is retired, as a Go duration. \"0s\" retires removed seats at once."
  type        = string
  default     = "10m"
}

variable "image_registry" {
  description = "Registry and path prefix of the Steadmesh images."
  type        = string
  default     = "ghcr.io/darcys22/steadmesh"
}

variable "image_tag" {
  description = "Image tag override; defaults to steadmesh_version."
  type        = string
  default     = null
}

variable "chart_repository" {
  description = "Helm repository of the platform chart."
  type        = string
  default     = "oci://ghcr.io/darcys22/steadmesh/charts"
}

variable "chart_path" {
  description = "Local chart directory to install instead of the published chart (development only)."
  type        = string
  default     = null
}

variable "postgres_image" {
  type    = string
  default = "postgres:16.4-alpine"
}

variable "postgres_storage" {
  type    = string
  default = "5Gi"
}

variable "timeout_seconds" {
  description = "How long to wait for the platform to become available."
  type        = number
  default     = 600
}

variable "extra_values" {
  description = "Additional chart values, merged over the module's (top-level keys replace). platform.componentURLs is controlled by remote_components."
  type        = any
  default     = {}
}

variable "credential_ledger_secret_name" {
  description = "Existing Secret in the platform namespace containing the stable credential-ledger encryption key. Empty disables sandbox credential delivery only. The key is created outside Terraform; only its Secret name is stored here."
  type        = string
  default     = ""
}

variable "credential_ledger_secret_key" {
  description = "Key within credential_ledger_secret_name containing a base64-encoded 32-byte encryption key. All platform replicas must share the same key."
  type        = string
  default     = "key"
}

variable "remote_components" {
  description = "Component roles managed independently with modules/component. Keep a name here while its deployment is stopped; requests fail closed rather than reverting to the core."
  type        = set(string)
  default     = []
  validation {
    condition = alltrue([
      for component in var.remote_components : contains(["board", "tasks", "memory", "messages", "delegation", "slack", "human-chat"], component)
    ])
    error_message = "remote_components must contain only board, tasks, memory, messages, delegation, slack or human-chat."
  }
}

variable "console_project_compartments" {
  description = "Additional named confidentiality compartments whose shared project board, task and note records may be reviewed by the trusted operator console."
  type        = set(string)
  default     = []
}

variable "console_review_private_chats" {
  description = "Allow trusted console operators to review private human and external conversation records. Off by default."
  type        = bool
  default     = false
}
