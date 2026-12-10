---
page_title: "steadmesh_organization Resource - Steadmesh"
subcategory: ""
description: |-
    An organisation of persistent agents (one AgentOrganization object). The provider owns its declared fields; the controller owns seats and status.
---

# steadmesh_organization (Resource)

An organisation of persistent agents (one AgentOrganization object). The provider owns its declared fields; the controller owns seats and status.

The provider validates and compiles the declaration during `plan`, as soon as its values are known: team templates are merged, `role:<name>` references are resolved through each seat's team templates, and grants and routes are checked against the seats and connections they name. Mistakes therefore fail the plan, not the apply. `resolved_seats` shows each seat's effective role and configuration revision, so a change to a shared template or instruction file shows which seats it affects.

## Example Usage

```terraform
# Instruction text is published as ConfigMaps in the organisation namespace and
# referenced by content digest, so editing a file shows up as a plan change.
module "culture" {
  source      = "github.com/darcys22/steadmesh//modules/instruction-bundle?ref=v0.8.0"
  name        = "acme-culture"
  namespace   = "acme-org"
  source_path = "${path.module}/instructions/culture.md"
}

module "representative_role" {
  source      = "github.com/darcys22/steadmesh//modules/instruction-bundle?ref=v0.8.0"
  name        = "acme-role-representative"
  namespace   = "acme-org"
  source_path = "${path.module}/instructions/representative.md"
}

module "engineer_role" {
  source      = "github.com/darcys22/steadmesh//modules/instruction-bundle?ref=v0.8.0"
  name        = "acme-role-engineer"
  namespace   = "acme-org"
  source_path = "${path.module}/instructions/engineer.md"
}

# Alice messages her representative over Slack. The representative delegates
# to an engineer, who can create Linear issues.
resource "steadmesh_organization" "acme" {
  key          = "acme"
  display_name = "Acme"

  spec = {
    culture_refs = [module.culture.ref]

    # Optional bounded, read-only worker fan-out; all workers share their
    # requester's model and execution budget and cannot spawn more workers.
    model_budgets = {
      organization_daily_output_tokens = 1000000
      execution_output_tokens          = 100000
    }
    elastic_teams = {
      enabled_seats              = ["engineer"]
      max_active_workers         = 20
      max_active_per_execution   = 10
      max_launches_per_execution = 20
      max_timeout_seconds        = 600
      templates = {
        researcher = {
          instructions = "Research the assigned question and cite your evidence."
          tool_names   = ["memory.read", "memory.search"]
        }
      }
    }

    team_templates = {
      engineering = { roles = { engineer = module.engineer_role.ref } }
    }
    teams = {
      engineering = { template = "engineering" }
    }

    harness_profiles = {
      claude = {
        adapter      = "claude-code"
        image_digest = "ghcr.io/darcys22/steadmesh/seat-claudecode:0.8.0"
        model        = { connection = "anthropic", id = "claude-sonnet-5-5" }
      }
      # Another seat could run Codex on OpenAI, or Pi on any compatible endpoint:
      # codex = { adapter = "codex", image_digest = "…/seat-codex:0.6.0",
      #           model = { connection = "openai", id = "gpt-5.5" } }
    }
    execution_profiles = {
      interactive = {
        backend      = "kubernetes"
        idle_policy  = "warm_then_stop"
        idle_timeout = "30m"
      }
    }
    sandbox_profiles = { standard = {} }

    memory_stores = {
      rep_alice = { retention = "retain" }
      engineer  = { retention = "retain" }
    }

    seats = {
      representative_alice = {
        display_name      = "Alice's representative"
        role_ref          = module.representative_role.ref
        harness_profile   = "claude"
        execution_profile = "interactive"
        sandbox_profile   = "standard"
        personal_memory   = "rep_alice"
        workspace         = { persistent = true }
      }
      engineer = {
        display_name      = "Engineer"
        role_ref          = "role:engineer" # resolved through the team template
        teams             = ["engineering"]
        harness_profile   = "claude"
        execution_profile = "interactive"
        sandbox_profile   = "standard"
        personal_memory   = "engineer"
        workspace         = { persistent = true }
      }
    }

    # Secrets are referenced, never inlined: k8s:<name> is a Kubernetes Secret
    # in the control-plane namespace, vault:<path> a Vault KV entry. Slack
    # needs bot_token and app_token; Anthropic and Linear need api_key.
    connections = {
      slack     = { adapter = "slack", account_id = "T0123456", secret_ref = "k8s:slack-credentials" }
      anthropic = { adapter = "anthropic", secret_ref = "k8s:anthropic-credentials" }
      linear    = { adapter = "linear", secret_ref = "k8s:linear-credentials", config = { team_id = "ENG" } }
    }

    grants = {
      engineering_linear = {
        subject    = "team:engineering"
        resource   = "connection:linear"
        operations = ["task.write"]
      }
    }

    message_routes = {
      alice_to_engineer = { from = "seat:representative_alice", to = "seat:engineer", reply = true }
    }

    channel_bindings = {
      alice = {
        connection       = "slack"
        external_user_id = "U0ALICE"
        seat             = "representative_alice"
        mode             = "direct_message"
      }
    }
  }

  timeouts {
    create = "15m"
    update = "15m"
  }
}

output "representatives" {
  value = steadmesh_organization.acme.connection_details.representatives
}
```

Instruction text (culture, team and role guidance) lives in ConfigMaps referenced as `configmap:<name>/<key>#sha256:<digest>`. The [`instruction-bundle`](https://github.com/darcys22/steadmesh/tree/main/modules/instruction-bundle) module publishes a Markdown file and returns that reference. The [`representative`](https://github.com/darcys22/steadmesh/tree/main/modules/representative), [`team-base`](https://github.com/darcys22/steadmesh/tree/main/modules/team-base) and [`team-engineering`](https://github.com/darcys22/steadmesh/tree/main/modules/team-engineering) modules produce ready-made entries for `spec`.

## Marketplace skills

`spec.skill_marketplaces` registers reviewed public GitHub repositories pinned to full lowercase 40-hex commit SHAs. Declaring a marketplace does not give every seat access. Each seat opts in with `skills.marketplaces`, an explicit allowlist of those stable keys. A key such as `reviewed` is an operator-chosen alias and need not match the upstream marketplace name. `skills.install` selects an individual `skill` inside a named `plugin`; it does not install an entire plugin.

- `explicit` (the default) loads only the Terraform-selected skills.
- `discover` additionally permits catalog discovery but not dynamic installation.
- `agent_choice` lets the agent choose skills only from its allowlist, with `max_dynamic_skills` defaulting to 16 (1–128). Static installs do not consume this limit.

Marketplace skill files work with Claude Code, Codex and Pi. The platform imports skill content, not plugin hooks, commands, agents, dependencies or MCP server configuration. Skills never add tool permissions, credentials or network access. Only public GitHub sources pinned to a commit are supported; URLs, local paths, private authenticated repositories, branches and tags are rejected. Review third-party content before allowing it.

An organization may register at most 128 sources; a seat may allow at most 32 and statically install at most 128 skills. Changing a source pin, allowlist, mode, cap or static selection changes the affected seat's configuration revision. An unallowed source does not change that seat's revision. Agent-selected skills are runtime state, not Terraform declaration drift.

Use the locals below in an existing organization: set `spec.skill_marketplaces = local.skill_marketplaces`, then set a seat's `skills = local.explicit_skills`, `local.discovery_only_skills` or `local.agent_choice_skills`. Supply a reviewed repository, real commit and separately specified plugin/skill identifiers; the example intentionally does not invent an immutable pin.

```terraform
# Add local.skill_marketplaces to an organization's spec.skill_marketplaces.
# Add local.explicit_skills or local.agent_choice_skills to a seat's skills.
# Review a public marketplace's .claude-plugin/marketplace.json and skill files
# at the selected commit before applying. This example does not supply a pin.
variable "skill_marketplace_repository" {
  type        = string
  description = "Reviewed public GitHub marketplace in owner/repo form."
}

variable "skill_marketplace_commit" {
  type        = string
  description = "Reviewed full immutable commit SHA, never a branch or tag."
  validation {
    condition     = can(regex("^[a-f0-9]{40}$", var.skill_marketplace_commit))
    error_message = "Use a full lowercase 40-hex commit SHA."
  }
}

variable "skill_plugin" {
  type        = string
  description = "Plugin name from the pinned marketplace manifest."
}

variable "skill_name" {
  type        = string
  description = "Individual skill within that plugin, specified separately."
}

locals {
  skill_marketplaces = {
    reviewed = {
      repository = var.skill_marketplace_repository
      ref        = var.skill_marketplace_commit
    }
  }

  # Static Terraform selection: no catalog discovery or dynamic installation.
  explicit_skills = {
    mode         = "explicit"
    marketplaces = ["reviewed"]
    install = [{
      marketplace = "reviewed"
      plugin      = var.skill_plugin
      skill       = var.skill_name
    }]
  }

  # Opt in to selection by the agent, only from the approved pinned source.
  # Static installs remain enforced and do not consume the dynamic cap.
  agent_choice_skills = {
    mode               = "agent_choice"
    marketplaces       = ["reviewed"]
    install            = local.explicit_skills.install
    max_dynamic_skills = 16
  }

  # Discovery alone permits listing, not agent-selected installation.
  discovery_only_skills = {
    mode         = "discover"
    marketplaces = ["reviewed"]
  }
}
```

## Readiness

With `wait_for_ready = true` (the default), create and update return only once the controller reports `OperationalReady=True` for the new generation. That means seats are provisioned, connections authenticated, channel ingress running and routes executable. If readiness is not reached within the timeout, the apply fails and lists the conditions that are not ready; the same conditions are in the `conditions` attribute.

A failed create leaves the resource tainted, so the next plan replaces it. After fixing the reported condition, untaint it rather than recreating the organisation: `terraform untaint steadmesh_organization.<name>`.

## Permission boundaries

Each grant preserves its operations and target restrictions as an independent clause. The adapter validates typed operation parameters and derives the actual execution targets; every target must be allowed. Account-wide searches require an unrestricted grant for that operation. Unknown or ambiguous fields are rejected.

GitHub platform-delivery grants never broaden sandbox tokens. A single sandbox connection requires uniform effective permissions across its repositories; split differing scopes into separate connections or use platform delivery. Sandbox credential delivery also requires the platform's durable credential ledger key. See [sandbox access](https://steadmesh.com/sandbox.html#github) and the [permission-hardening rollout](https://steadmesh.com/operations.html#permission-upgrade) before upgrading existing organisations.

## Data retention

`data_retention` controls what happens when the resource is destroyed. With `retain` (the default), the agents are stopped and their access revoked, but workspace volumes and platform records (conversations, memory) are kept; a seat declared later with `adopt_from` can take over a retired seat's data. With `delete`, the volumes and records are deleted too. External resources such as Slack workspaces and Linear projects are never deleted.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `display_name` (String) Human-readable organisation name.
- `key` (String) Stable organisation key; also the AgentOrganization object name. Changing it replaces the organisation.
- `spec` (Attributes) Typed organisation specification. Templates are resolved by the provider; the object receives the resolved specification. (see [below for nested schema](#nestedatt--spec))

### Optional

- `data_retention` (String) Data retention on organisation deletion: retain (the default applied by the compiler) or delete.
- `timeouts` (Block, Optional) (see [below for nested schema](#nestedblock--timeouts))
- `wait_for_ready` (Boolean) Wait for OperationalReady=True on the current generation after create and update.

### Read-Only

- `conditions` (List of Object) Observed status conditions, sorted by type. Each has type (e.g. OperationalReady, ConnectionsAuthenticated), status (True, False or Unknown), reason and message. (see [below for nested schema](#nestedatt--conditions))
- `connection_details` (Attributes) Stable, non-secret connection details reported by the controller. (see [below for nested schema](#nestedatt--connection_details))
- `effective_revision` (String) Effective revision reported by the controller.
- `id` (String) Immutable organisation ID assigned by the platform (status.organizationID); the object UID until the controller has assigned one.
- `manifest_digest` (String) Digest of the compiled effective manifest. Changes when the declaration, a template or the live object changes.
- `resolved_seats` (Map of Object) Compiled per-seat summary, so template changes show the affected seats in the plan. Keyed by seat key; each entry has role_ref, teams, harness_profile and config_revision (the seat's configuration revision). (see [below for nested schema](#nestedatt--resolved_seats))

<a id="nestedatt--spec"></a>
### Nested Schema for `spec`

Optional:

- `access_profiles` (Attributes Map) Sandbox access profiles: practical access from a seat's sandbox, one plugin per field. Seats and teams name them; a seat gets the union. Without any, a seat reaches only the platform. See docs/sandbox.html. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--access_profiles))
- `channel_bindings` (Attributes Map) Bindings of verified human identities to representative seats. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--channel_bindings))
- `connections` (Attributes Map) Connections to external services. Secrets are references only. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--connections))
- `culture_refs` (List of String) Ordered organisation culture instruction references (configmap:<name>/<key>#sha256:<digest>).
- `elastic_teams` (Attributes) Bounded temporary workers for selected seats. Requires positive organization and execution output-token budgets. Workers inherit requester model/runtime authorization and cannot launch nested workers. (see [below for nested schema](#nestedatt--spec--elastic_teams))
- `execution_profiles` (Attributes Map) Execution profiles. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--execution_profiles))
- `flow_compartments` (Map of String) Immutable confidentiality compartments keyed by seat:, team:, memory:, workspace:, binding:, or connection:. Unassigned resources share the default compartment. Data paths must stay within one compartment.
- `grants` (Attributes Map) Access grants. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--grants))
- `harness_profiles` (Attributes Map) Harness profiles. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--harness_profiles))
- `memory_stores` (Attributes Map) Memory stores. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--memory_stores))
- `message_routes` (Attributes Map) Permitted message routes. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--message_routes))
- `model_budgets` (Attributes) Enforced cumulative output-token budgets. Input tokens and dollar costs are not capped. Daily windows reset at 00:00 UTC. Zero scope limits are unlimited; at least one must be positive. (see [below for nested schema](#nestedatt--spec--model_budgets))
- `sandbox_profiles` (Attributes Map) Sandbox profiles. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--sandbox_profiles))
- `seats` (Attributes Map) Seats: persistent agent identities. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--seats))
- `shared_workspaces` (Attributes Map) Shared workspaces. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--shared_workspaces))
- `skill_marketplaces` (Attributes Map) Up to 128 approved immutable public GitHub skill marketplaces. Keys are operator-chosen aliases, independent of upstream marketplace names. Declaring a source grants nothing until a seat explicitly allows it. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--skill_marketplaces))
- `team_templates` (Attributes Map) Reusable team templates. Resolved by the provider before the object is written. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--team_templates))
- `teams` (Attributes Map) Concrete teams. Durable membership is declared on seats; runtime pool membership is not Terraform state. Keyed by stable key. (see [below for nested schema](#nestedatt--spec--teams))
- `timezone` (String) IANA time zone in which seats read and schedule times of day, e.g. Australia/Melbourne. A channel binding can set its human's own. Default UTC.
- `work_publication` (Attributes) Publish the work items of shared memory stores to a tracker so people can follow progress there. Optional: agents coordinate through memory and messages either way, and a failing tracker never blocks them. Personal stores are never published. (see [below for nested schema](#nestedatt--spec--work_publication))

<a id="nestedatt--spec--access_profiles"></a>
### Nested Schema for `spec.access_profiles`

Optional:

- `browser` (Attributes) A headless browser tool (needs a -browser seat image); its traffic goes through the egress gateway. (see [below for nested schema](#nestedatt--spec--access_profiles--browser))
- `egress` (Attributes) Hosts the seat may reach through the egress gateway (enable_egress). Changes apply live; removed hosts close open connections within seconds. (see [below for nested schema](#nestedatt--spec--access_profiles--egress))
- `github` (Attributes) Repository access through a github connection. (see [below for nested schema](#nestedatt--spec--access_profiles--github))
- `network` (Attributes) Direct connections to IP ranges, enforced by NetworkPolicy. (see [below for nested schema](#nestedatt--spec--access_profiles--network))
- `tools` (Attributes) Binaries the seat image must provide; the seat does not start without them. (see [below for nested schema](#nestedatt--spec--access_profiles--tools))

<a id="nestedatt--spec--access_profiles--browser"></a>
### Nested Schema for `spec.access_profiles.browser`

Optional:

- `session` (Attributes) A signed-in session to load. (see [below for nested schema](#nestedatt--spec--access_profiles--browser--session))

<a id="nestedatt--spec--access_profiles--browser--session"></a>
### Nested Schema for `spec.access_profiles.browser.session`

Required:

- `connection` (String) A browser_session connection.



<a id="nestedatt--spec--access_profiles--egress"></a>
### Nested Schema for `spec.access_profiles.egress`

Required:

- `hosts` (List of String) example.com, *.example.com (subdomains) or host:port. Without a port, 443 and 80.


<a id="nestedatt--spec--access_profiles--github"></a>
### Nested Schema for `spec.access_profiles.github`

Required:

- `connection` (String) A github connection.
- `permissions` (Map of String) contents, pull_requests, issues or metadata => read or write.
- `repos` (List of String) owner/name repositories.

Optional:

- `delivery` (String) platform (default): operations through the platform; the credential never enters the sandbox. sandbox: git and gh in the sandbox receive a credential (a scoped, hour-long token with a GitHub App).


<a id="nestedatt--spec--access_profiles--network"></a>
### Nested Schema for `spec.access_profiles.network`

Required:

- `rules` (Attributes List) Allowed ranges. (see [below for nested schema](#nestedatt--spec--access_profiles--network--rules))

<a id="nestedatt--spec--access_profiles--network--rules"></a>
### Nested Schema for `spec.access_profiles.network.rules`

Required:

- `cidr` (String) IP range, e.g. 10.0.5.0/24.

Optional:

- `ports` (List of Number) Ports; empty allows every port.
- `protocol` (String) tcp (default), udp or sctp.



<a id="nestedatt--spec--access_profiles--tools"></a>
### Nested Schema for `spec.access_profiles.tools`

Required:

- `binaries` (List of String) Binary names, e.g. git, gh, curl.



<a id="nestedatt--spec--channel_bindings"></a>
### Nested Schema for `spec.channel_bindings`

Required:

- `connection` (String) Communication connection key.
- `external_user_id` (String) Verified external user ID.
- `seat` (String) Representative seat key.

Optional:

- `mode` (String) direct_message.
- `timezone` (String) The human's IANA time zone; their representative reads and schedules times of day in it. Defaults to the organisation's.


<a id="nestedatt--spec--connections"></a>
### Nested Schema for `spec.connections`

Required:

- `adapter` (String) Connector adapter: slack, terminal, linear, anthropic, openai or model (any compatible model endpoint).

Optional:

- `account_id` (String) Authorised account or workspace identity.
- `approval_operations` (List of String) Exact connector write operations requiring a single-use approval.
- `approval_reviewers` (List of String) Kubernetes-authenticated human usernames allowed to review these actions.
- `config` (Map of String) Adapter configuration, e.g. team_id for linear.
- `endpoint_ref` (String) Base URL override (fakes, self-hosted). For model connections, the API base, usually ending in /v1.
- `model` (Attributes) What a model connection serves. Defaults for anthropic and openai; the model adapter must declare its APIs. Claims are verified at readiness. (see [below for nested schema](#nestedatt--spec--connections--model))
- `ownership` (String) external (default) or managed.
- `required` (Boolean) Whether the connection must authenticate before the organisation is ready. By default model connections a harness uses and communication connections with channel bindings are required; others, such as a work tracker, are optional: their failures are reported as IntegrationsDegraded but never block readiness or internal work.
- `secret_ref` (String) vault:<path> or k8s:<secret-name>. Never a raw credential.

<a id="nestedatt--spec--connections--model"></a>
### Nested Schema for `spec.connections.model`

Optional:

- `apis` (List of String) APIs the endpoint serves: anthropic_messages, openai_responses, openai_chat.
- `auth` (String) How the credential is sent: bearer (default), x-api-key or header:<Name>.
- `models` (Attributes List) Models the endpoint serves. When set, harness profiles may only select these, and readiness checks each. (see [below for nested schema](#nestedatt--spec--connections--model--models))
- `verify` (String) Readiness check: request (default; a minimal request per API and model), models (list models) or none.

<a id="nestedatt--spec--connections--model--models"></a>
### Nested Schema for `spec.connections.model.models`

Required:

- `id` (String) Model identifier.

Optional:

- `apis` (List of String) APIs this model is served on; empty means all of the connection's APIs.




<a id="nestedatt--spec--elastic_teams"></a>
### Nested Schema for `spec.elastic_teams`

Required:

- `enabled_seats` (List of String) Existing seats permitted to launch elastic workers.
- `max_active_per_execution` (Number) Active worker limit per execution, 1–32.
- `max_active_workers` (Number) Organization-wide active worker limit, 1–1024.
- `max_launches_per_execution` (Number) Lifetime launches per execution, including retries, 1–128.
- `max_timeout_seconds` (Number) Maximum worker timeout, 1–1200 seconds.
- `templates` (Attributes Map) Nonempty map of stable worker template keys. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates))

Optional:

- `draining` (Boolean) Prevent all new disposable worker launches, including legacy tasks and branches, while existing workers finish. Defaults to false.

<a id="nestedatt--spec--elastic_teams--templates"></a>
### Nested Schema for `spec.elastic_teams.templates`

Required:

- `instructions` (String) Role instructions, nonempty UTF-8, at most 8192 bytes.

Optional:

- `execution_profile` (String) Optional assertion: must equal every enabled seat's execution profile. Omit to inherit each requester's pinned runtime resources.
- `harness_profile` (String) Optional assertion: must equal every enabled seat's harness profile. Omit to inherit each requester's pinned model and harness.
- `seat` (Attributes) Native pool seat configuration; forbidden for legacy elastic teams. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates--seat))
- `tool_names` (List of String) Read-only tools: memory.stores, memory.list, memory.read, memory.search, memory.history, work.get, work.list. Further restricted by requester grants. Omitted or empty means no delegated tools.

<a id="nestedatt--spec--elastic_teams--templates--seat"></a>
### Nested Schema for `spec.elastic_teams.templates.seat`

Required:

- `execution_profile` (String) Execution profile key.
- `harness_profile` (String) Harness profile key.
- `role_ref` (String) Role instruction reference, or role:<key> resolved from the seat's team templates.
- `sandbox_profile` (String) Sandbox profile key.

Optional:

- `access_profiles` (List of String) Access profiles granted to this seat, in addition to its teams'.
- `adopt_from` (String) Explicitly adopt the retained data of a retired seat ID.
- `display_name` (String) Display name.
- `instruction_refs` (List of String) Additional seat-scoped instruction references.
- `personal_memory` (String) Personal memory store key.
- `skills` (Attributes) Marketplace skills for Claude Code, Codex and Pi. Omitted means disabled. Only selected skill files are loaded, never plugin hooks, commands, agents or MCP servers; skills grant no additional access. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates--seat--skills))
- `teams` (List of String) Ordered team memberships.
- `worker_policy` (Attributes) Ceiling for every disposable worker launched by this seat. An empty object denies all worker tools and memory stores. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates--seat--worker_policy))
- `workspace` (Attributes) Workspace binding. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates--seat--workspace))

<a id="nestedatt--spec--elastic_teams--templates--seat--skills"></a>
### Nested Schema for `spec.elastic_teams.templates.seat.skills`

Required:

- `marketplaces` (List of String) Nonempty allowlist of up to 32 organization skill_marketplaces keys. Every static or dynamic install must belong to one of these marketplaces.

Optional:

- `install` (Attributes List) Up to 128 individual skills to install before execution, in every mode. A plugin and a skill are distinct identifiers; installing a skill does not enable the rest of its plugin. (see [below for nested schema](#nestedatt--spec--elastic_teams--templates--seat--skills--install))
- `max_dynamic_skills` (Number) Maximum active agent-selected skills, excluding static installs. Only valid for agent_choice; 1–128, default 16.
- `mode` (String) explicit (default): static installs only; discover: also allow catalog listing without dynamic installation; agent_choice: allow bounded agent-selected installs from the allowlist.

<a id="nestedatt--spec--elastic_teams--templates--seat--skills--install"></a>
### Nested Schema for `spec.elastic_teams.templates.seat.skills.install`

Required:

- `marketplace` (String) An allowed skill_marketplaces key.
- `plugin` (String) Plugin identifier in that marketplace: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.
- `skill` (String) Individual skill identifier inside the plugin: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.



<a id="nestedatt--spec--elastic_teams--templates--seat--worker_policy"></a>
### Nested Schema for `spec.elastic_teams.templates.seat.worker_policy`

Optional:

- `memory_stores` (List of String) Exact memory store keys this seat may delegate.
- `tool_names` (List of String) Exact read-only tool names this seat may delegate.


<a id="nestedatt--spec--elastic_teams--templates--seat--workspace"></a>
### Nested Schema for `spec.elastic_teams.templates.seat.workspace`

Optional:

- `persistent` (Boolean) Persistent per-seat workspace.
- `shared` (List of String) Shared workspace keys to mount (requires a grant).





<a id="nestedatt--spec--execution_profiles"></a>
### Nested Schema for `spec.execution_profiles`

Required:

- `backend` (String) Sandbox backend (kubernetes).

Optional:

- `cpu_limit` (String) CPU limit quantity.
- `cpu_request` (String) CPU request quantity.
- `idle_policy` (String) warm, warm_then_stop or suspend.
- `idle_timeout` (String) Idle timeout duration, at least 1m.
- `memory_limit` (String) Memory limit quantity.
- `memory_request` (String) Memory request quantity.
- `required_features` (List of String) Backend features that must be supported.
- `service_class` (String) interactive or background.
- `storage_class` (String) Storage class of per-seat workspace volumes (cluster default when empty).
- `workspace_size_gb` (Number) Per-seat workspace size in GB.


<a id="nestedatt--spec--grants"></a>
### Nested Schema for `spec.grants`

Required:

- `operations` (List of String) Allowed operations.
- `resource` (String) connection:<key>, memory:<key> or workspace:<key>.
- `subject` (String) seat:<key> or team:<key>.

Optional:

- `targets` (List of String) Optional target restrictions.


<a id="nestedatt--spec--harness_profiles"></a>
### Nested Schema for `spec.harness_profiles`

Required:

- `adapter` (String) Harness adapter: claude-code, codex, pi or fake.
- `image_digest` (String) Pinned harness image.

Optional:

- `config` (Map of String) Adapter configuration.
- `model` (Attributes) The model the harness uses and the connection that serves it. (see [below for nested schema](#nestedatt--spec--harness_profiles--model))
- `required_capabilities` (List of String) Capabilities the adapter must support.
- `startup_fallback` (Attributes) Explicit pre-start failover for a missing harness executable only. Never replays deliveries or switches native sessions. All profiles must use the same operator-provided multi-harness image; task workers keep the primary only. (see [below for nested schema](#nestedatt--spec--harness_profiles--startup_fallback))

<a id="nestedatt--spec--harness_profiles--model"></a>
### Nested Schema for `spec.harness_profiles.model`

Required:

- `connection` (String) A model connection.
- `id` (String) Model identifier sent to the endpoint. The platform rejects requests from the seat for any other model.

Optional:

- `api` (String) anthropic_messages, openai_responses or openai_chat. When unset, the first API the harness speaks that the connection and model also serve.
- `effort` (String) Portable reasoning effort; translated by the pinned harness. Unsupported values and conflicting native settings fail compilation. Omit for harness defaults. Labels do not imply equal cost across models.
- `settings` (Map of String) Harness-specific model settings: effort (claude-code); reasoning_effort (codex); thinking, context_window, max_tokens, reasoning (pi).


<a id="nestedatt--spec--harness_profiles--startup_fallback"></a>
### Nested Schema for `spec.harness_profiles.startup_fallback`

Required:

- `max_attempts` (Number) Total attempts including the primary, 1–8 and no greater than the approved chain length.
- `profiles` (List of String) Ordered list of 1–7 existing alternative profiles. No duplicates, self-references or nested fallback. Every alternative preserves the primary's required capabilities.
- `total_timeout` (String) Positive Go duration at most 5m, shared by all startup attempts and additionally bounded by the parent context.



<a id="nestedatt--spec--memory_stores"></a>
### Nested Schema for `spec.memory_stores`

Optional:

- `backing_class` (String) Backing store class (postgres).
- `capacity_mb` (Number) Declared capacity in MB.
- `retention` (String) retain (default) or delete.


<a id="nestedatt--spec--message_routes"></a>
### Nested Schema for `spec.message_routes`

Required:

- `from` (String) seat:<key> or team:<key>.
- `to` (String) seat:<key> or team:<key>.

Optional:

- `bidirectional` (Boolean) Permit both directions.
- `reply` (Boolean) Recipient may reply within conversations opened on this route.


<a id="nestedatt--spec--model_budgets"></a>
### Nested Schema for `spec.model_budgets`

Optional:

- `execution_output_tokens` (Number) Output tokens across all requests in each execution.
- `max_request_output_tokens` (Number) Maximum reserved output tokens per request, default 4096. Lowered to available budget headroom.
- `organization_daily_output_tokens` (Number) Output tokens per UTC day across the organisation.
- `seat_daily_output_tokens` (Number) Output tokens per UTC day for each seat.


<a id="nestedatt--spec--sandbox_profiles"></a>
### Nested Schema for `spec.sandbox_profiles`

Optional:

- `filesystem_policy_ref` (String) Filesystem policy (workspace_only).
- `network_policy_ref` (String) Network policy (deny_all_except_platform).
- `required_enforcement` (List of String) Enforcement features that must be active.
- `runtime_class` (String) Kubernetes RuntimeClass.


<a id="nestedatt--spec--seats"></a>
### Nested Schema for `spec.seats`

Required:

- `execution_profile` (String) Execution profile key.
- `harness_profile` (String) Harness profile key.
- `role_ref` (String) Role instruction reference, or role:<key> resolved from the seat's team templates.
- `sandbox_profile` (String) Sandbox profile key.

Optional:

- `access_profiles` (List of String) Access profiles granted to this seat, in addition to its teams'.
- `adopt_from` (String) Explicitly adopt the retained data of a retired seat ID.
- `display_name` (String) Display name.
- `instruction_refs` (List of String) Additional seat-scoped instruction references.
- `personal_memory` (String) Personal memory store key.
- `skills` (Attributes) Marketplace skills for Claude Code, Codex and Pi. Omitted means disabled. Only selected skill files are loaded, never plugin hooks, commands, agents or MCP servers; skills grant no additional access. (see [below for nested schema](#nestedatt--spec--seats--skills))
- `teams` (List of String) Ordered team memberships.
- `worker_policy` (Attributes) Ceiling for every disposable worker launched by this seat. An empty object denies all worker tools and memory stores. (see [below for nested schema](#nestedatt--spec--seats--worker_policy))
- `workspace` (Attributes) Workspace binding. (see [below for nested schema](#nestedatt--spec--seats--workspace))

<a id="nestedatt--spec--seats--skills"></a>
### Nested Schema for `spec.seats.skills`

Required:

- `marketplaces` (List of String) Nonempty allowlist of up to 32 organization skill_marketplaces keys. Every static or dynamic install must belong to one of these marketplaces.

Optional:

- `install` (Attributes List) Up to 128 individual skills to install before execution, in every mode. A plugin and a skill are distinct identifiers; installing a skill does not enable the rest of its plugin. (see [below for nested schema](#nestedatt--spec--seats--skills--install))
- `max_dynamic_skills` (Number) Maximum active agent-selected skills, excluding static installs. Only valid for agent_choice; 1–128, default 16.
- `mode` (String) explicit (default): static installs only; discover: also allow catalog listing without dynamic installation; agent_choice: allow bounded agent-selected installs from the allowlist.

<a id="nestedatt--spec--seats--skills--install"></a>
### Nested Schema for `spec.seats.skills.install`

Required:

- `marketplace` (String) An allowed skill_marketplaces key.
- `plugin` (String) Plugin identifier in that marketplace: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.
- `skill` (String) Individual skill identifier inside the plugin: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.



<a id="nestedatt--spec--seats--worker_policy"></a>
### Nested Schema for `spec.seats.worker_policy`

Optional:

- `memory_stores` (List of String) Exact memory store keys this seat may delegate.
- `tool_names` (List of String) Exact read-only tool names this seat may delegate.


<a id="nestedatt--spec--seats--workspace"></a>
### Nested Schema for `spec.seats.workspace`

Optional:

- `persistent` (Boolean) Persistent per-seat workspace.
- `shared` (List of String) Shared workspace keys to mount (requires a grant).



<a id="nestedatt--spec--shared_workspaces"></a>
### Nested Schema for `spec.shared_workspaces`

Required:

- `access_mode` (String) ReadWriteMany or ReadOnlyMany.

Optional:

- `retention` (String) retain (default) or delete.
- `size_gb` (Number) Size in GB.
- `storage_class` (String) Storage class.


<a id="nestedatt--spec--skill_marketplaces"></a>
### Nested Schema for `spec.skill_marketplaces`

Required:

- `ref` (String) Required full lowercase 40-hex commit SHA. Branches and tags are not allowed.
- `repository` (String) Public GitHub owner/repo. URLs, local paths and private authenticated sources are not supported.


<a id="nestedatt--spec--team_templates"></a>
### Nested Schema for `spec.team_templates`

Optional:

- `extends` (String) Template this template extends.
- `instruction_refs` (List of String) Ordered team instruction references.
- `parameters` (Map of String) Template parameters.
- `roles` (Map of String) Role key to role instruction reference; seats select one with role_ref = "role:<key>".
- `shared_memory` (Map of List of String) Memory store key to operations granted to members of a team using this template.


<a id="nestedatt--spec--teams"></a>
### Nested Schema for `spec.teams`

Optional:

- `access_profiles` (List of String) Access profiles granted to every member.
- `context` (Attributes) Independent self-context editing permissions. Team memberships union permissions; these never grant memory access. (see [below for nested schema](#nestedatt--spec--teams--context))
- `coordination` (Attributes) Coordination policy, independent of pooling, tools and message authority. (see [below for nested schema](#nestedatt--spec--teams--coordination))
- `instruction_refs` (List of String) Additional ordered team instruction references.
- `parameters` (Map of String) Parameters overriding template parameters.
- `pool` (Attributes) Native participant pool with independent seat identities. Runtime membership never changes declared seats. (see [below for nested schema](#nestedatt--spec--teams--pool))
- `shared_memory` (Map of List of String) Memory store key to operations granted to members.
- `template` (String) Team template to instantiate.

<a id="nestedatt--spec--teams--context"></a>
### Nested Schema for `spec.teams.context`

Optional:

- `editable_instructions` (Boolean) Allow members to edit only their own versioned instructions, subject to require_instruction_approval. Default false.
- `editable_summary` (Boolean) Allow members to edit only their own versioned summary. Default false.
- `instruction_approvers` (List of String) Explicit seat:<member-key> or team:<this-team> reviewers. Reviewers union across team memberships; approval grants no other authority.
- `require_instruction_approval` (Boolean) Require reviewed proposals for instruction edits. Requires editable_instructions and explicit instruction_approvers. Any team approval requirement wins across memberships.


<a id="nestedatt--spec--teams--coordination"></a>
### Nested Schema for `spec.teams.coordination`

Optional:

- `max_messages_per_execution` (Number) Bounded coordination messages per execution, 1–1000; default 20.
- `mission` (String) Initial mission, at most 8192 UTF-8 bytes.
- `mission_editors` (List of String) Explicit seat:<member-key> or team:<this-team> selectors. Empty grants no agent mission-edit permission.
- `mode` (String) declared (default) or self_organising. Neither grants routes or tools.
- `review_policy` (String) none (default) or required. Required review needs a work_store.
- `work_store` (String) Unique shared work board store. Requires explicit team read, write and revise grants.


<a id="nestedatt--spec--teams--pool"></a>
### Nested Schema for `spec.teams.pool`

Required:

- `max_members` (Number) Maximum active participants, 1–1024.
- `templates` (Attributes Map) Explicit participant templates. Owning team membership is automatically included; all authority uses ordinary team/seat grants and access profiles. (see [below for nested schema](#nestedatt--spec--teams--pool--templates))

Optional:

- `drain_timeout_seconds` (Number) Graceful drain bound, 1–3600 seconds; default 300.
- `draining` (Boolean) Stop admission while existing members drain. Default false.
- `idle_timeout_seconds` (Number) Idle retirement bound, 1–86400 seconds; default 900.
- `min_members` (Number) Minimum participants, 0–1024, default 0; cannot exceed max_members.
- `retention_seconds` (Number) Retired private-data retention. Zero (default) retains indefinitely; 1–2592000 seconds explicitly opts into automatic cleanup after retirement.

<a id="nestedatt--spec--teams--pool--templates"></a>
### Nested Schema for `spec.teams.pool.templates`

Required:

- `instructions` (String) Task instructions, nonempty UTF-8, at most 8192 bytes.
- `seat` (Attributes) Independent seat configuration. Fixed personal_memory and adopt_from are forbidden; private memory is runtime allocated. (see [below for nested schema](#nestedatt--spec--teams--pool--templates--seat))

Optional:

- `execution_profile` (String) Legacy only; use seat.execution_profile.
- `harness_profile` (String) Legacy only; use seat.harness_profile.
- `tool_names` (List of String) Legacy only; must be omitted in native pools.

<a id="nestedatt--spec--teams--pool--templates--seat"></a>
### Nested Schema for `spec.teams.pool.templates.seat`

Required:

- `execution_profile` (String) Execution profile key.
- `harness_profile` (String) Harness profile key.
- `role_ref` (String) Role instruction reference, or role:<key> resolved from the seat's team templates.
- `sandbox_profile` (String) Sandbox profile key.

Optional:

- `access_profiles` (List of String) Access profiles granted to this seat, in addition to its teams'.
- `adopt_from` (String) Explicitly adopt the retained data of a retired seat ID.
- `display_name` (String) Display name.
- `instruction_refs` (List of String) Additional seat-scoped instruction references.
- `personal_memory` (String) Personal memory store key.
- `skills` (Attributes) Marketplace skills for Claude Code, Codex and Pi. Omitted means disabled. Only selected skill files are loaded, never plugin hooks, commands, agents or MCP servers; skills grant no additional access. (see [below for nested schema](#nestedatt--spec--teams--pool--templates--seat--skills))
- `teams` (List of String) Ordered team memberships.
- `worker_policy` (Attributes) Ceiling for every disposable worker launched by this seat. An empty object denies all worker tools and memory stores. (see [below for nested schema](#nestedatt--spec--teams--pool--templates--seat--worker_policy))
- `workspace` (Attributes) Workspace binding. (see [below for nested schema](#nestedatt--spec--teams--pool--templates--seat--workspace))

<a id="nestedatt--spec--teams--pool--templates--seat--skills"></a>
### Nested Schema for `spec.teams.pool.templates.seat.skills`

Required:

- `marketplaces` (List of String) Nonempty allowlist of up to 32 organization skill_marketplaces keys. Every static or dynamic install must belong to one of these marketplaces.

Optional:

- `install` (Attributes List) Up to 128 individual skills to install before execution, in every mode. A plugin and a skill are distinct identifiers; installing a skill does not enable the rest of its plugin. (see [below for nested schema](#nestedatt--spec--teams--pool--templates--seat--skills--install))
- `max_dynamic_skills` (Number) Maximum active agent-selected skills, excluding static installs. Only valid for agent_choice; 1–128, default 16.
- `mode` (String) explicit (default): static installs only; discover: also allow catalog listing without dynamic installation; agent_choice: allow bounded agent-selected installs from the allowlist.

<a id="nestedatt--spec--teams--pool--templates--seat--skills--install"></a>
### Nested Schema for `spec.teams.pool.templates.seat.skills.install`

Required:

- `marketplace` (String) An allowed skill_marketplaces key.
- `plugin` (String) Plugin identifier in that marketplace: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.
- `skill` (String) Individual skill identifier inside the plugin: lowercase letters, digits, underscores or hyphens; 1–128 characters, starting with a letter or digit.



<a id="nestedatt--spec--teams--pool--templates--seat--worker_policy"></a>
### Nested Schema for `spec.teams.pool.templates.seat.worker_policy`

Optional:

- `memory_stores` (List of String) Exact memory store keys this seat may delegate.
- `tool_names` (List of String) Exact read-only tool names this seat may delegate.


<a id="nestedatt--spec--teams--pool--templates--seat--workspace"></a>
### Nested Schema for `spec.teams.pool.templates.seat.workspace`

Optional:

- `persistent` (Boolean) Persistent per-seat workspace.
- `shared` (List of String) Shared workspace keys to mount (requires a grant).






<a id="nestedatt--spec--work_publication"></a>
### Nested Schema for `spec.work_publication`

Required:

- `connection` (String) Tracker connection key, e.g. a Linear connection.
- `stores` (List of String) Shared memory stores whose work items are published.



<a id="nestedblock--timeouts"></a>
### Nested Schema for `timeouts`

Optional:

- `create` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).
- `delete` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours). Setting a timeout for a Delete operation is only applicable if changes are saved into state before the destroy operation occurs.
- `update` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).


<a id="nestedatt--conditions"></a>
### Nested Schema for `conditions`

Read-Only:

- `message` (String)
- `reason` (String)
- `status` (String)
- `type` (String)


<a id="nestedatt--connection_details"></a>
### Nested Schema for `connection_details`

Read-Only:

- `namespace` (String) Namespace the organisation's seats run in.
- `organization_id` (String) Immutable organisation ID assigned by the platform.
- `representatives` (Map of Object) Representative seats by human, keyed by channel binding. Each has seat, seat_id, connection, adapter, external_user_id and mode, so you can tell people which identity reaches their representative. (see [below for nested schema](#nestedatt--connection_details--representatives))
- `status_endpoint` (String) Platform URL of the organisation's runtime status. It is on the internal API, which accepts only the controller's identity.

<a id="nestedatt--connection_details--representatives"></a>
### Nested Schema for `connection_details.representatives`

Read-Only:

- `adapter` (String)
- `connection` (String)
- `external_user_id` (String)
- `mode` (String)
- `seat` (String)
- `seat_id` (String)



<a id="nestedatt--resolved_seats"></a>
### Nested Schema for `resolved_seats`

Read-Only:

- `config_revision` (String)
- `harness_profile` (String)
- `role_ref` (String)
- `teams` (List of String)

## Import

```shell
# Import an organisation into this configuration by namespace/key.
terraform import steadmesh_organization.acme acme-org/acme

# Adopt an AgentOrganization that has no declaration owner yet.
terraform import steadmesh_organization.acme acme-org/acme/adopt
```

An organisation already owned by another declaration owner, for example a Helm release, cannot be imported.
