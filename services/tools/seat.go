package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/connections"
	"github.com/darcys22/steadmesh/services/gateway"
	"github.com/darcys22/steadmesh/services/policy"
	"github.com/darcys22/steadmesh/services/store"
)

// maxStatusSeats bounds the status tool's answer.
const maxStatusSeats = 20

func (r *Registry) selfTools() []*tool {
	return []*tool{
		{name: "self", description: "Describe this seat: identity, instruction sources, memory stores, recipients and connections.",
			schema: `{"type":"object","properties":{},"additionalProperties":false}`, allowed: always,
			handle: func(_ context.Context, c *Call) (any, error) { return Self(c.Seat, c.Org), nil }},
		{name: "status", description: "Report the technical state (running, stopped, queued work) of this seat and the seats it communicates with. Use it to explain real delays.",
			schema:  `{"type":"object","properties":{"seats":{"type":"array","items":{"type":"string"},"maxItems":20}},"additionalProperties":false}`,
			allowed: always, handle: r.status},
		{name: "handoff.update", description: "Replace this seat's portable handoff: current objective, unresolved questions, and relevant record, message and operation ids. It is restored after restarts.",
			schema:   `{"type":"object","properties":{"objective":{"type":"string"},"unresolved":{"type":"array","items":{"type":"string"}},"record_ids":{"type":"array","items":{"type":"string"}},"pending_message_ids":{"type":"array","items":{"type":"string"}},"operation_ids":{"type":"array","items":{"type":"string"}},"notes":{"type":"string"}},"additionalProperties":false}`,
			mutating: true, allowed: always, handle: r.handoff},
	}
}

func adapterKind(adapter string) string { return compile.DefaultCatalog().Connectors[adapter].Kind }

// invocable reports whether connections.invoke serves a connector kind:
// work trackers and code hosts (GitHub), whose operations go through the
// gateway and its ledger.
func invocable(kind string) bool { return kind == "tracker" || kind == "code_host" }

// Self describes the seat from its committed manifest.
func Self(seat *store.Seat, org *store.Organization) runtimeapi.Self {
	sm := &seat.Manifest
	out := runtimeapi.Self{
		OrganizationID: seat.OrganizationID, OrganizationKey: org.Key, OrganizationName: org.Manifest.Spec.DisplayName,
		SeatID: seat.ID, SeatKey: seat.Key, DisplayName: sm.DisplayName, Teams: sm.Teams, IsRepresentative: sm.IsRepresentative,
		ConfigRevision: seat.ConfigRevision, PolicyRevision: seat.PolicyRevision, ChannelBindings: sm.ChannelBindings,
		Instructions: []runtimeapi.InstructionInfo{}, MemoryStores: []runtimeapi.MemoryStoreInfo{},
		Recipients: []runtimeapi.RecipientInfo{}, Connections: []runtimeapi.ConnectionInfo{},
		RetiringUntil: seat.RetireBy, Timezone: sm.Timezone,
	}
	if out.Timezone == "" {
		out.Timezone = "UTC"
	}
	for _, i := range sm.Instructions {
		out.Instructions = append(out.Instructions, runtimeapi.InstructionInfo{Ref: i.Ref, Scope: i.Scope, Order: i.Order})
	}
	out.MemoryStores = memoryStoreInfos(sm)
	for _, e := range sm.SendTo {
		out.Recipients = append(out.Recipients, runtimeapi.RecipientInfo{Seat: e.Seat, DisplayName: displayName(&org.Manifest, e.Seat), CanReply: e.Reply})
	}
	conns := policy.Connections(sm)
	keys := make([]string, 0, len(conns))
	for k := range conns {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var ops []string
		for _, clause := range conns[k] {
			ops = append(ops, clause.Operations...)
		}
		slices.Sort(ops)
		out.Connections = append(out.Connections, runtimeapi.ConnectionInfo{Key: k, Adapter: org.Manifest.Spec.Connections[k].Adapter, Operations: slices.Compact(ops)})
	}
	return out
}

type seatStatus struct {
	Seat             string     `json:"seat"`
	State            string     `json:"state"`
	Detail           string     `json:"detail,omitempty"`
	Running          bool       `json:"running"`
	Pending          int        `json:"pending_messages"`
	OldestPendingAge float64    `json:"oldest_pending_age_seconds,omitempty"`
	Dead             int        `json:"dead_letters,omitempty"`
	LastActivity     *time.Time `json:"last_activity,omitempty"`
	OnCurrentConfig  bool       `json:"on_current_config"`
	// RetiringUntil is set for a seat that is retiring and takes no new messages.
	RetiringUntil *time.Time `json:"retiring_until,omitempty"`
}

func (r *Registry) status(ctx context.Context, c *Call) (any, error) {
	var a struct {
		Seats []string `json:"seats"`
	}
	if err := decode(c, &a); err != nil {
		return nil, err
	}
	reachable := policy.Reachable(&c.Seat.Manifest)
	keys := []string{c.Seat.Key}
	var unknown []string
	if len(a.Seats) == 0 {
		a.Seats = reachable
	}
	for _, k := range a.Seats {
		switch {
		case k == c.Seat.Key:
		case slices.Contains(reachable, k) && len(keys) < maxStatusSeats:
			keys = append(keys, k)
		default:
			unknown = append(unknown, k)
		}
	}
	rt, err := r.d.Store.SeatRuntimes(ctx, c.Seat.OrganizationID, keys)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := map[string]any{}
	var others []seatStatus
	for _, k := range keys {
		s, ok := rt[k]
		if !ok {
			unknown = append(unknown, k)
			continue
		}
		st := seatStatus{Seat: k, State: s.State, Detail: s.StateDetail, Running: s.LeaseExpiresAt.After(now),
			Pending: s.PendingDeliveries, OldestPendingAge: s.OldestPendingAge, Dead: s.DeadDeliveries, LastActivity: s.LastActivity,
			OnCurrentConfig: s.AdoptedRevision != "" && s.AdoptedRevision == c.Org.Manifest.Seats[k].ConfigRevision, RetiringUntil: s.RetireBy}
		if k == c.Seat.Key {
			out["self"] = st
		} else {
			others = append(others, st)
		}
	}
	out["seats"] = nonNilSlice(others)
	if len(unknown) > 0 {
		out["not_reachable"] = unknown
	}
	return out, nil
}

func (r *Registry) handoff(ctx context.Context, c *Call) (any, error) {
	var h runtimeapi.Handoff
	if err := decode(c, &h); err != nil {
		return nil, err
	}
	if err := r.d.Store.SaveHandoff(ctx, c.fence(), h); err != nil {
		return nil, err
	}
	return map[string]any{"saved": true}, nil
}

func hasInvocable(sm *compile.SeatManifest, org *compile.Manifest) bool {
	for k := range policy.Connections(sm) {
		if invocable(adapterKind(org.Spec.Connections[k].Adapter)) {
			return true
		}
	}
	return false
}

func (r *Registry) connectionTools() []*tool {
	return []*tool{
		{name: "connections.list", description: "List the external connections this seat may use and the granted operations and targets.",
			schema:  `{"type":"object","properties":{},"additionalProperties":false}`,
			allowed: func(sm *compile.SeatManifest, _ *compile.Manifest) bool { return len(policy.Connections(sm)) > 0 },
			handle:  r.connectionsList},
		{name: "connections.invoke", description: "Invoke a granted operation on a work-tracker or code-host (GitHub) connection. Use the adapter's exact parameter names; authorization targets are derived from the resources the operation actually uses, not a separate target field. Every resource in a multi-target call must be granted; account-wide searches and lists need an unscoped operation grant. Each call is recorded in the operation ledger; reusing an idempotency_key returns the recorded operation instead of repeating it. An unknown status means the outcome could not be confirmed: check the tracker before retrying.",
			schema:   `{"type":"object","properties":{"connection":{"type":"string"},"operation":{"type":"string"},"params":{"type":"object"},"idempotency_key":{"type":"string","maxLength":200}},"required":["connection","operation"],"additionalProperties":false}`,
			mutating: true, allowed: hasInvocable, handle: r.invoke},
		{name: "operations.get", description: "Get a recorded connector operation of this seat by id.",
			schema:  `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`,
			allowed: hasInvocable, handle: r.operation},
	}
}

func (r *Registry) connectionsList(_ context.Context, c *Call) (any, error) {
	type info struct {
		Key        string   `json:"key"`
		Adapter    string   `json:"adapter"`
		Kind       string   `json:"kind"`
		Operations []string `json:"operations"`
		Targets    []string `json:"targets,omitempty"`
		Invocable  bool     `json:"invocable"`
	}
	conns := policy.Connections(&c.Seat.Manifest)
	out := []info{}
	for k, clauses := range conns {
		adapter := c.Org.Manifest.Spec.Connections[k].Adapter
		kind := adapterKind(adapter)
		for _, cp := range clauses {
			out = append(out, info{Key: k, Adapter: adapter, Kind: kind, Operations: cp.Operations, Targets: cp.Targets, Invocable: invocable(kind)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.Key != y.Key {
			return x.Key < y.Key
		}
		if n := slices.Compare(x.Targets, y.Targets); n != 0 {
			return n < 0
		}
		return slices.Compare(x.Operations, y.Operations) < 0
	})
	return map[string]any{"connections": out}, nil
}

func (r *Registry) invoke(ctx context.Context, c *Call) (any, error) {
	var a struct {
		Connection     string          `json:"connection"`
		Operation      string          `json:"operation"`
		Params         json.RawMessage `json:"params"`
		IdempotencyKey string          `json:"idempotency_key"`
	}
	if err := decode(c, &a); err != nil {
		return nil, err
	}
	if len(a.IdempotencyKey) > 200 {
		return nil, toolErr("invalid", "idempotency_key exceeds 200 bytes")
	}
	op, err := r.d.Gateway.Invoke(ctx, gateway.Request{Seat: c.Seat, Generation: c.Generation, ExecutionID: c.ExecutionID, WorkerID: c.WorkerID,
		Connection: a.Connection, Operation: a.Operation, Params: a.Params, IdempotencyKey: a.IdempotencyKey})
	var approval *store.ApprovalNeeded
	if errors.As(err, &approval) {
		message := "Await operator review, then retry the identical call in this execution"
		if approval.State == "denied" {
			message = "The operator denied this connector action"
		}
		return nil, &Error{Code: "approval_" + approval.State, Message: message, Details: map[string]any{"approval_id": approval.ID}}
	}
	if errors.Is(err, connections.ErrNotConfigured) {
		return nil, toolErr("unavailable", "%s", err.Error())
	}
	if err != nil {
		return nil, err
	}
	return bounded(op), nil
}

// bounded omits an oversized connector result; the receipt identifies the
// external record.
func bounded(op *runtimeapi.Operation) *runtimeapi.Operation {
	if len(op.Result) > MaxResultBytes/2 {
		op.Result = json.RawMessage(`{"omitted":"result exceeds the tool result bound; use the receipt"}`)
	}
	return op
}

func (r *Registry) operation(ctx context.Context, c *Call) (any, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(c, &a); err != nil {
		return nil, err
	}
	op, err := r.d.Store.Operation(ctx, c.Seat.OrganizationID, c.Seat.ID, a.ID)
	if err != nil {
		return nil, err
	}
	return bounded(op), nil
}
