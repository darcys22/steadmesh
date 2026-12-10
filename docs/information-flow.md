# Confidentiality compartments

A seat may copy any information it reads into a later message, tool call, model request, handoff, or workspace. Assign the seat and every resource it may use to one confidentiality compartment. Steadmesh rejects a configuration that would connect different compartments. Existing permission checks still govern each operation within a compartment.

## Configure an isolated seat

In the Terraform organization resource, add this map inside `spec`. This example assumes a payroll reviewer with personal memory, team-shared records, a model connection and a tracker. Each key references an existing resource.

```hcl
flow_compartments = {
  "seat:payroll_reviewer"       = "payroll"
  "team:payroll"                = "payroll"
  "memory:payroll_reviewer"     = "payroll"
  "memory:payroll_records"      = "payroll"
  "connection:payroll_model"    = "payroll"
  "connection:payroll_tracker"  = "payroll"
}
```

Resources omitted from the map share the default compartment. Add `workspace:<key>` entries for shared workspace mounts and `binding:<key>` entries for human channel bindings. Classify the binding, its seat, and its channel connection together. A classified seat can only send data to a tracker or model with the same compartment, including each configured startup fallback. An external representative API caller currently has access only to the default compartment. Named human bindings continue to use their declared channel connection.

The compiler checks resolved team membership, grants, routes, workspace mounts, channel bindings, model selections, credential delivery, and board publication. A one-way message route also gives the sender access to free-form status information about its neighbor, so both seats must share a compartment. Native pool seats and their generated personal memory inherit the pool team's compartment. On retirement, the platform sends the handoff summary only to representatives in the retiring seat's compartment. Disposable workers inherit their parent's compartment and remain subject to their own task permissions.

## Rollout and retained state

Set a compartment when introducing a resource. Steadmesh records the first assignment for each key, including the default compartment. Removing the resource, retiring or adopting its seat, omitting the map, or retaining the organization on deletion preserves that assignment. The sync transaction rejects changes to a recorded assignment. Credential references and configured external account IDs are pinned too, so renaming a connection cannot repurpose the same declared credential across compartments.

The database migration assigns existing resources to the default compartment. For an existing installation, provision fresh seat, storage, and connection identities to establish a classified workload. Use separate external accounts and credentials with access only to that compartment's recipients, records and repositories. Different secret names may still identify credentials for the same external service account. Operators must verify the downstream permission boundary and restrict who can review connector approvals.

## Deployment boundary

Classified seats require platform-mediated egress. Direct CIDRs, gateway host rules, sandbox-delivered GitHub credentials, and browser profiles are rejected. Kubernetes renders platform-only egress for classified seats and their disposable workers. The controller resolves the platform hostname and pins its address for the pod. Use a CNI and node configuration that enforce the isolation policy, including against node-local services. Broader additive NetworkPolicies selecting these pods can expand their network access.

The control plane, cluster and database administrators, console operators, approved recipients, configured providers, and their retention and notification policies are trusted for the data they handle. The compartment applies to the whole seat, including retained state. It does not inspect content, declassify selected text, or provide covert-channel isolation.
