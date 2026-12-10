# Agent security as a systems problem

Steadmesh treats an agent's model, harness, workspace, generated tool arguments,
and retrieved content as untrusted. A model can propose an operation; it does
not grant itself authority. Inspired by [Agent Security is a Systems Problem](https://arxiv.org/abs/2605.18991).

## Enforcement today

| Boundary | Trusted enforcement |
| --- | --- |
| Seat identity | Authenticated runtime API; server-selected seat/organization |
| Tool admission | Committed manifest, delegated worker tool ceiling, registered JSON input schema |
| Resource access | Independent capability clauses, message routes, memory grants |
| Mutation | Lease-generation fence and store transaction |
| Connector operations | Gateway resolves actual targets; scoped authorization and operation ledger |
| Direct sandbox access | Kubernetes isolation, scoped credentials and configured network egress |

Tool discovery is advisory, not an authorization decision. The registry checks
the current capability manifest again on dispatch. Its trusted input schemas
are compiled at startup and invalid contracts stop startup. Before handlers
run, the registry rejects malformed or ambiguous JSON (including duplicate
keys at any depth), case aliases and unexpected fields where a schema is closed,
missing required fields, and schema constraint violations. Raw argument values
are not rewritten or defaulted; integer values within the 64-bit range are preserved for exact
validation, while fractions use bounded binary64 semantics. Input is bounded to 1 MiB and 16 levels of nesting. Omitted or
explicit null arguments retain their existing empty-object semantics.
The HTTP tool envelope also rejects duplicate/unknown fields and trailing JSON.

Platform tool admission emits a structured log with seat, organization,
execution, policy revision, tool, decision and reason, without raw arguments.
An admission is **not** proof of successful execution or authorization of a
specific target: downstream policy and fencing may still deny it. Logs are
operational telemetry, not a tamper-proof audit ledger.

## Disposable worker permissions

A seat's optional `worker_policy` sets an operator-owned ceiling for its disposable workers. A task may request a narrower `execution_policy`. Both accept `tool_names` and `memory_stores`. An explicit empty policy grants zero delegated tools and stores. Omitting both policies preserves the existing worker defaults. The selected tools must also fit the platform's read-only worker surface and the parent seat's grants.

Admission records the effective policy digest with the run. The platform authenticates the worker pod on claim and checks its authority on subsequent requests. A revised seat configuration revokes workers started under the previous revision. The worker's configured primary model is a separate capability.

To derive a scope from a reviewable instruction such as “Read records in engineering”, follow the [task policy proposal walkthrough](task-policy-proposals.md). Verification binds the instruction, seat identity and live configuration revision before emitting a task or seat policy.

## Information flow compartments

Operators can assign a confidentiality compartment to seats, teams, memory stores, shared workspaces, connections and channel bindings in the organisation's `flow_compartments` map. Keys take the form `seat:reviewer` or `memory:engineering`. Omitted resources belong to the default compartment. The compiler checks the resolved graph, including inherited team grants, message routes, model connections and startup fallbacks. A classified seat can only reach resources in its compartment through the supported channels.

The platform pins classifications across revisions and retirement. Existing identities begin in the default compartment on upgrade. Provision new identities and storage to introduce a compartment for an existing deployment. Cross-compartment transfers require a separate operator process. This release treats an entire seat and its retained state as belonging to one compartment. It does not track individual documents or words as they move through a model.

Classified workloads rely on Kubernetes network policy enforcement. The controller resolves the platform endpoint for these pods. The cluster must also restrict node-local services. Direct browser and network egress and sandbox-delivered connector credentials are incompatible with a classified seat. Operators must also segregate the underlying provider accounts, workspaces and credentials and control administrator access to the cluster and database. See the [compartment configuration and adoption guide](information-flow.md).

## Connector approvals

Operators can require a named reviewer for selected tracker and code-host gateway writes. The reviewer can inspect the resolved action in `orgctl approvals`. Approval binds the action's arguments, target, request identity, policy and execution and expires. The gateway rechecks authority and consumes the approval as it admits the connector effect. An exact completed retry can return the existing receipt. See the [connector approval workflow](connector-approvals.md).

## Instruction provenance

The harness receives operator instructions through its trusted bootstrap. Inbound deliveries carry their platform-assigned origin and sender. Agent-authored recovery text is presented as turn content, and tool results and marketplace skills retain source context. These distinctions help the model interpret an instruction. The platform still checks each requested action, including actions a model chooses after reading untrusted content.

## Trust assumptions

A compromised model can choose any action allowed by its effective permissions. These controls limit the resources and destinations that action can reach. The platform, deployment operators, Kubernetes control plane and configured external services remain trusted for the data they handle. The approval and compartment controls apply to the documented Steadmesh paths. External applications, provider retention, and administrator exports need their own controls.
