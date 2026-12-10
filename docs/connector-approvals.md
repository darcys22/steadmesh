# Human approval for connector writes

An organization can require a named reviewer to approve selected Linear or GitHub writes. Add both fields to the connection in the organization spec. Existing seat grants still determine who may invoke each operation and which targets they may address.

```yaml
connections:
  tracker:
    adapter: linear
    secret_ref: k8s:linear
    approval_operations: [project.create, task.write]
    approval_reviewers: ["oidc:alice@example.org"]
```

Use the exact username returned by Kubernetes TokenReview for the human's identity. Configure your cluster's identity provider to authenticate user tokens issued for the `steadmesh-approval` audience. The platform rejects Kubernetes system identities, including service accounts. Keep the token in the reviewer's environment. A GitHub connection with protected operations must use platform credential delivery.

## Review and retry

1. An authorized seat calls `connections.invoke` within an active execution. For a new protected write, the tool returns `approval_pending` and an `approval_id`. The external connector has received no write.
2. On the operator's machine, set `STEADMESH_APPROVAL_URL` to the platform's HTTPS endpoint or loopback port-forward URL and `STEADMESH_APPROVAL_TOKEN` to the reviewer's user token. List pending actions, then inspect the target, execution, full arguments and expiry for the requested ID.

   ```sh
   orgctl approvals list
   orgctl approvals show "$id"
   ```

3. Use the displayed binding hash to authorize that action or deny it.

   ```sh
   orgctl approvals approve "$id" "$binding_hash"
   # To reject the action instead:
   orgctl approvals deny "$id" "$binding_hash"
   ```

4. Have the originating execution retry the identical call with the same idempotency key before the request expires. The gateway consumes approval and records the pending connector operation in one transaction. Duplicate calls read the existing receipt. A denied action returns `approval_denied`. An operator decision alone does not dispatch the write.

Review requests expire 15 minutes after creation. Starting a new execution, changing the request, or syncing a changed organization manifest requires fresh review for any new effect. Identical retries of a recorded operation retain the ordinary stable-seat, policy-checked receipt semantics. Each seat may have up to 32 outstanding requests. The review queue shows at most 100 current pending requests per call. The detail endpoint exposes exact connector arguments to named reviewers. These can contain private text. The scheduler removes the argument payload after expiry and retains the binding hash and decision metadata.

The gate covers supported tracker and code-host writes through the capability gateway. Deployment-owned system operations, channel delivery, and arbitrary external actions performed outside that gateway have separate enforcement boundaries.
