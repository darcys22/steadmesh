# Generating a task execution policy

An operator can derive a disposable worker's tool and memory store ceiling from a controlled English instruction. Both commands read the current `AgentSeat` and its revision-matched manifest ConfigMap through the selected Kubernetes context. The proposed permissions must fit both the seat's grants and its configured worker ceiling. The seat ID, organisation ID, configuration revision, exact instruction, resulting policy and policy digest form the review record.

```sh
scope=(--context production --namespace engineering --name org --seat reviewer)
intent='Read records and search records in engineering, runbooks.'
orgctl policy propose "${scope[@]}" --intent "$intent" > proposal.json
cat proposal.json
orgctl policy verify "${scope[@]}" --intent "$intent" --candidate proposal.json > scope.json
jq -s '.[0] + .[1]' task.json scope.json > reviewed-task.json
```

The example uses Bash. Supply `reviewed-task.json` as the arguments to `tasks.start` on the selected seat. Runtime admission applies the active seat and worker ceilings. The CLI writes JSON to stdout and has no cluster mutation or task-launch step. To adopt the verified scope as an operator-owned ceiling for every child of this seat, run the same verify command with `--emit seat` and set the resulting `worker_policy` on that seat in the organisation declaration. Review and apply the declaration through the normal configuration workflow. For an existing task carrying an execution policy, replace the entire policy object with the verified one to avoid retaining old permissions. Keep the original operator instruction independently of a candidate supplied by a model or another party. A changed seat identity, revision, digest or scope requires reviewing a fresh proposal.

Write one sentence in the form `<action> and <action> in <store>, <store>`, or `Use no tools.` Each action must be granted on every listed store. Use separate tasks when different stores need different operations. Identifiers must be exact memory store keys.

| Action | Selected tool | Seat memory grant |
| --- | --- | --- |
| List stores | `memory.stores` | `read` |
| List records | `memory.list` | `read` |
| Read records | `memory.read` | `read` |
| Search records | `memory.search` | `search` |
| Read history | `memory.history` | `history` |
| Read work items | `work.get` | `read` |
| List work items | `work.list` | `read` |

For example, “Read records in engineering unless they contain customer data” is rejected because the runtime cannot enforce that content condition with tool and store ceilings. The verification claim covers the documented grammar and current bounds. Reviewing the operator's original goal remains a human decision.
