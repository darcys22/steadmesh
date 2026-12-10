package compile

import (
	"fmt"

	"github.com/darcys22/steadmesh/pkg/access"
	"github.com/darcys22/steadmesh/pkg/spec"
)

func declaredFlowResources(o *spec.OrganizationSpec) map[string]string {
	resources := map[string]string{}
	add := func(kind string, keys []string) {
		for _, k := range keys {
			id := kind + ":" + k
			resources[id] = o.FlowCompartments[id]
		}
	}
	add("seat", sortedKeys(o.Seats))
	add("team", sortedKeys(o.Teams))
	add("connection", sortedKeys(o.Connections))
	add("memory", sortedKeys(o.MemoryStores))
	add("workspace", sortedKeys(o.SharedWorkspaces))
	add("binding", sortedKeys(o.ChannelBindings))
	return resources
}

// CheckFlowCompartments validates the resolved graph and returns the assignments
// to pin with the organization revision. A seat can retain all data it reads;
// even a one-way route allows querying the other seat's free-form status.
func CheckFlowCompartments(o *spec.OrganizationSpec, seats map[string]SeatManifest) (map[string]string, Errors) {
	resources := declaredFlowResources(o)
	var errs Errors
	for _, id := range sortedKeys(o.FlowCompartments) {
		if _, ok := resources[id]; !ok || !keyPattern.MatchString(o.FlowCompartments[id]) {
			errs = append(errs, FieldError{"flow_compartments." + id, "requires a declared resource and a lowercase compartment key"})
		}
	}
	// Include known aliases in the durable ledger. Rotating a connection key
	// should never reclassify the underlying credential or external account.
	assign := func(id, key, label string) {
		if previous, ok := resources[id]; ok && previous != label {
			errs = append(errs, FieldError{"flow_compartments.connection:" + key, "shared credential or external account has a different compartment"})
			return
		}
		resources[id] = label
	}
	for _, k := range sortedKeys(o.Connections) {
		c := o.Connections[k]
		label := resources["connection:"+k]
		if c.SecretRef != "" {
			assign("credential:"+c.SecretRef, k, label)
		}
		if c.AccountID != "" {
			assign("account:"+c.Adapter+":"+c.AccountID, k, label)
		}
	}
	edge := func(from, to string) {
		a, ok := resources[from]
		b, exists := resources[to]
		if !ok || !exists || a != b {
			errs = append(errs, FieldError{"flow_compartments." + from, fmt.Sprintf("data path to %s crosses compartment boundary", to)})
		}
	}
	for _, k := range sortedKeys(seats) {
		sm := seats[k]
		id := "seat:" + k
		if sm.FlowCompartment != resources[id] {
			errs = append(errs, FieldError{"flow_compartments." + id, "resolved seat compartment differs from operator policy"})
		}
		if len(o.FlowCompartments) == 0 {
			continue
		}
		if _, ok := o.Seats[k]; !ok || sm.Key != k {
			errs = append(errs, FieldError{"flow_compartments." + id, "resolved identity differs from seat key"})
		}
		if sm.PersonalMemory != "" {
			edge(id, "memory:"+sm.PersonalMemory)
		}
		for _, t := range sm.Teams {
			edge(id, "team:"+t)
		}
		for _, cap := range sm.Capabilities {
			edge(id, cap.Resource)
		}
		for _, ws := range sm.Workspace.Shared {
			edge(id, "workspace:"+ws)
		}
		for _, e := range sm.SendTo {
			edge(id, "seat:"+e.Seat)
		}
		for _, e := range sm.ReceiveFrom {
			edge(id, "seat:"+e.Seat)
		}
		for _, b := range sm.ChannelBindings {
			edge(id, "binding:"+b)
		}
		if sm.Harness.Model != nil {
			edge(id, "connection:"+sm.Harness.Model.Connection)
		}
		for _, candidate := range sm.StartupFallbacks {
			if candidate.Harness.Model != nil {
				edge(id, "connection:"+candidate.Harness.Model.Connection)
			}
		}
		if a := sm.Access; a != nil {
			if a.Browser != nil && a.Browser.SessionConnection != "" {
				edge(id, "connection:"+a.Browser.SessionConnection)
			}
			for _, g := range a.GitHub {
				edge(id, "connection:"+g.Connection)
			}
			if sm.FlowCompartment == "" {
				continue
			}
			if a.Browser != nil || len(a.Network)+len(a.Egress) > 0 {
				errs = append(errs, FieldError{"flow_compartments." + id, "classified seats require platform-mediated egress"})
			}
			for _, g := range a.GitHub {
				if g.Delivery != access.DeliveryPlatform {
					errs = append(errs, FieldError{"flow_compartments." + id, "classified seats require platform credential delivery"})
				}
			}
		}
	}
	if len(o.FlowCompartments) > 0 {
		for _, k := range sortedKeys(o.ChannelBindings) {
			b := o.ChannelBindings[k]
			edge("binding:"+k, "seat:"+b.Seat)
			edge("binding:"+k, "connection:"+b.Connection)
		}
		if p := o.WorkPublication; p != nil {
			for _, store := range p.Stores {
				edge("memory:"+store, "connection:"+p.Connection)
			}
		}
	}
	return resources, errs
}

// InheritPoolCompartment attaches server-generated resource identities to the
// pool's compartment before validating its expanded graph.
func InheritPoolCompartment(o *spec.OrganizationSpec, team, seat, personal string) {
	if label := o.FlowCompartments["team:"+team]; label != "" {
		o.FlowCompartments["seat:"+seat] = label
		if personal != "" {
			o.FlowCompartments["memory:"+personal] = label
		}
	}
}
