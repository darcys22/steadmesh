mock_provider "kubernetes" {}
mock_provider "helm" {}
mock_provider "random" {}

variables {
  steadmesh_version = "0.8.0"
  system_namespace  = "test-system"
}

run "default_monolith" {
  command = plan

  assert {
    condition     = length(output.component_urls) == 0
    error_message = "Existing deployments must continue to run all components locally."
  }
}

run "stable_external_components" {
  command = plan
  variables {
    remote_components = ["board", "slack"]
    extra_values = {
      platform = {
        metricsPort = 9190
      }
    }
  }

  assert {
    condition = tomap(output.component_urls) == tomap({
      board = "http://steadmesh-board.test-system.svc:8080"
      slack = "http://steadmesh-slack.test-system.svc:8080"
    })
    error_message = "The component URLs must match independent Service names in the existing namespace."
  }

  assert {
    condition     = yamldecode(helm_release.platform.values[0]).platform.componentURLs.board == output.component_urls.board
    error_message = "Platform value overrides must not silently drop the component route."
  }

  assert {
    condition     = yamldecode(helm_release.platform.values[0]).platform.metricsPort == 9190
    error_message = "The routing configuration must preserve unrelated platform value overrides."
  }
}

run "invalid_component" {
  command = plan
  variables {
    remote_components = ["not-a-component"]
  }
  expect_failures = [var.remote_components]
}
