terraform {
  required_version = ">= 1.5.0"
  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = ">= 2.30.0"
    }
  }
}

locals {
  name        = "steadmesh-${var.component}"
  channel     = contains(["slack", "human-chat"], var.component)
  auth_needed = !local.channel
  selector    = { "app.kubernetes.io/name" = local.name }
  labels = merge(local.selector, {
    "app.kubernetes.io/part-of" = "steadmesh"
    "steadmesh.io/component"    = var.component
  })
  environment = merge(
    {
      STEADMESH_COMPONENT = var.component
      LISTEN_ADDR         = ":8080"
      METRICS_LISTEN_ADDR = ":9090"
      CONTROLLER_USERNAME = "system:serviceaccount:${var.namespace}:steadmesh-controller"
    },
    local.channel ? {
      SECRETS_NAMESPACE           = var.namespace
      CREDENTIAL_REFRESH_INTERVAL = var.credential_refresh_interval
      CREDENTIAL_GRACE            = var.credential_grace
      CREDENTIAL_MAX_STALE        = var.credential_max_stale
    } : {},
    var.vault != null ? {
      VAULT_ADDR     = var.vault.address
      VAULT_ROLE     = var.vault.role
      VAULT_MOUNT    = var.vault.mount
      VAULT_JWT_PATH = var.vault.jwt_path
    } : {}
  )
}

resource "kubernetes_service_account_v1" "component" {
  metadata {
    name      = local.name
    namespace = var.namespace
    labels    = local.labels
  }
}

resource "kubernetes_cluster_role_binding_v1" "token_review" {
  count = local.auth_needed ? 1 : 0
  metadata {
    name   = "${var.namespace}-${local.name}-auth-delegator"
    labels = local.labels
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "ClusterRole"
    name      = "system:auth-delegator"
  }
  subject {
    kind      = "ServiceAccount"
    name      = kubernetes_service_account_v1.component.metadata[0].name
    namespace = var.namespace
  }
}

resource "kubernetes_role_v1" "secrets" {
  count = local.channel ? 1 : 0
  metadata {
    name      = "${local.name}-secrets"
    namespace = var.namespace
    labels    = local.labels
  }
  rule {
    api_groups = [""]
    resources  = ["secrets"]
    verbs      = ["get", "list", "watch"]
  }
}

resource "kubernetes_role_binding_v1" "secrets" {
  count = local.channel ? 1 : 0
  metadata {
    name      = "${local.name}-secrets"
    namespace = var.namespace
    labels    = local.labels
  }
  role_ref {
    api_group = "rbac.authorization.k8s.io"
    kind      = "Role"
    name      = kubernetes_role_v1.secrets[0].metadata[0].name
  }
  subject {
    kind      = "ServiceAccount"
    name      = kubernetes_service_account_v1.component.metadata[0].name
    namespace = var.namespace
  }
}

resource "kubernetes_service_v1" "component" {
  metadata {
    name      = local.name
    namespace = var.namespace
    labels    = local.labels
  }
  spec {
    type     = "ClusterIP"
    selector = local.selector
    port {
      name        = "http"
      port        = 8080
      target_port = "http"
    }
    port {
      name        = "metrics"
      port        = 9090
      target_port = "metrics"
    }
  }
}

# Only the core gateway needs to reach this private endpoint. Seat egress
# policies continue to select the core's existing platform label.
resource "kubernetes_network_policy_v1" "component" {
  metadata {
    name      = local.name
    namespace = var.namespace
    labels    = local.labels
  }
  spec {
    pod_selector {
      match_labels = local.selector
    }
    policy_types = ["Ingress"]
    ingress {
      from {
        pod_selector {
          match_labels = { "app.kubernetes.io/name" = "steadmesh-platform" }
        }
      }
      ports {
        protocol = "TCP"
        port     = "http"
      }
    }
  }
}

resource "kubernetes_deployment_v1" "component" {
  metadata {
    name      = local.name
    namespace = var.namespace
    labels    = local.labels
  }
  spec {
    replicas = var.replicas
    strategy {
      type = local.channel ? "Recreate" : "RollingUpdate"
    }
    selector {
      match_labels = local.selector
    }
    template {
      metadata {
        labels = local.labels
      }
      spec {
        service_account_name            = kubernetes_service_account_v1.component.metadata[0].name
        automount_service_account_token = true
        enable_service_links            = false
        security_context {
          run_as_non_root = true
          run_as_user     = 65532
          seccomp_profile {
            type = "RuntimeDefault"
          }
        }
        container {
          name              = "component"
          image             = "${var.image_registry}/platform:${var.image_tag}"
          image_pull_policy = var.image_pull_policy
          dynamic "env" {
            for_each = local.environment
            content {
              name  = env.key
              value = env.value
            }
          }
          env {
            name = "DATABASE_URL"
            value_from {
              secret_key_ref {
                name = var.database_secret
                key  = var.database_secret_key
              }
            }
          }
          port {
            name           = "http"
            container_port = 8080
          }
          port {
            name           = "metrics"
            container_port = 9090
          }
          liveness_probe {
            http_get {
              path = "/healthz"
              port = "http"
            }
            period_seconds = 20
          }
          readiness_probe {
            http_get {
              path = "/readyz"
              port = "http"
            }
            period_seconds = 10
          }
          resources {
            requests = var.resources.requests
            limits   = var.resources.limits
          }
          security_context {
            allow_privilege_escalation = false
            read_only_root_filesystem  = true
            run_as_non_root            = true
            capabilities {
              drop = ["ALL"]
            }
          }
        }
      }
    }
  }
  wait_for_rollout = true

  lifecycle {
    precondition {
      condition     = !local.channel || var.replicas <= 1
      error_message = "Slack and human-chat may have no more than one replica to avoid duplicate ingress."
    }
    precondition {
      condition     = var.vault == null || local.channel
      error_message = "Only Slack and human-chat roles resolve connection secrets from Vault."
    }
  }
  depends_on = [
    kubernetes_cluster_role_binding_v1.token_review,
    kubernetes_role_binding_v1.secrets,
    kubernetes_network_policy_v1.component,
  ]
}
