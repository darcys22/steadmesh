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

## Threat model and limits

A compromised model can still choose any operation within its legitimate
authority, including writing misleading content or transferring private data
to an already-authorized destination. Input schemas prevent ambiguous or
malformed requests, not harmful intent. No claim is made that labels in prompts
provide provable instruction/data separation, or that platform admission
covers arbitrary shell commands. The sandbox and direct credential delivery
are separate trust boundaries.

## Next security layers

1. **Execution-scoped authority.** An operator-approved task policy should
   restrict (never expand) the committed seat manifest. Bind it to
   authenticated execution and lease identity, persist the policy hash, and
   intersect independently scoped grants at every boundary. Apply the same
   restriction to child tasks, credential issuance and network access; deny
   delegation that widens authority. Do not let an LLM approve its own policy.
2. **Information flow.** Define operator-owned source and destination labels.
   Track a conservative execution-level union of labels when sensitive data
   is exposed; deny writes to sinks whose policy does not accept every label.
   Include memory, messages, connector results, workspace, persisted sessions
   and model endpoints. Enforce before release, including direct sandbox
   egress; prohibit unlabeled bypasses. Label persistence across resumes and
   delegation is necessary. Declassification must be a separately authorized
   action, not a model assertion.
3. **Action-specific approvals.** Bind approvals to the exact operation,
   canonical arguments, target, identity, policy revision and expiry.
   Consume approval atomically with effect admission; changing arguments or
   revoking policy invalidates it. Retain existing idempotency semantics.
4. **Instruction provenance.** Keep operator instructions, human requests,
   agent messages and external content attributed by trusted ingress.
   Provenance is useful to enforcement but is not proof that a transformer
   will ignore malicious text. Treat model-based detectors as supplementary.

The first change hardens the existing tool reference-monitor boundary. The
remaining layers are proposed, not implemented by this change. They require
cross-boundary enforcement and adversarial integration tests before claiming
end-to-end guarantees.
