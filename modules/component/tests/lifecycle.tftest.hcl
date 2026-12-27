mock_provider "kubernetes" {}

variables {
  component = "board"
  namespace = "test-system"
  image_tag = "test"
}

run "permanent_board" {
  command = plan

  assert {
    condition     = output.endpoint == "http://steadmesh-board.test-system.svc:8080"
    error_message = "Board must have a stable, distinct component endpoint."
  }

  assert {
    condition     = kubernetes_deployment_v1.component.spec[0].replicas == "1"
    error_message = "A component starts with one replica."
  }

  assert {
    condition     = length(kubernetes_role_v1.secrets) == 0
    error_message = "Board may reference the database secret but must not have Kubernetes secret-read RBAC."
  }

  assert {
    condition     = length(kubernetes_cluster_role_binding_v1.token_review) == 1
    error_message = "The component must be able to authenticate agent calls independently."
  }
}

run "pause_tasks" {
  command = plan
  variables {
    component = "tasks"
    replicas  = 0
  }

  assert {
    condition     = kubernetes_deployment_v1.component.spec[0].replicas == "0"
    error_message = "A task tracker component can be paused."
  }

  assert {
    condition     = output.endpoint == "http://steadmesh-tasks.test-system.svc:8080"
    error_message = "Pausing a component retains its Service and endpoint."
  }

  assert {
    condition     = kubernetes_service_v1.component.spec[0].type == "ClusterIP"
    error_message = "Components must not be exposed to the public internet."
  }
}

run "slack_singleton" {
  command = plan
  variables {
    component = "slack"
  }

  assert {
    condition     = kubernetes_deployment_v1.component.spec[0].strategy[0].type == "Recreate"
    error_message = "Channel components must avoid overlapping rolling updates."
  }

  assert {
    condition     = length(kubernetes_role_v1.secrets) == 1 && length(kubernetes_cluster_role_binding_v1.token_review) == 0
    error_message = "Slack needs connection secret retrieval, not agent TokenReview."
  }
}

run "reject_duplicate_channel_ingress" {
  command = plan
  variables {
    component = "human-chat"
    replicas  = 2
  }
  expect_failures = [kubernetes_deployment_v1.component]
}

run "reject_tool_component_vault" {
  command = plan
  variables {
    vault = {
      address = "https://vault.example.com"
      role    = "board"
    }
  }
  expect_failures = [kubernetes_deployment_v1.component]
}
