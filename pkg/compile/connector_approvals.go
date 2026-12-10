package compile

import (
	"slices"
	"strings"

	"github.com/darcys22/steadmesh/pkg/access"
	"github.com/darcys22/steadmesh/pkg/spec"
)

func (c *compiler) checkApprovalPolicy(o *spec.OrganizationSpec, key string, conn spec.Connection, adapter ConnectorInfo) {
	if len(conn.ApprovalOperations) == 0 && len(conn.ApprovalReviewers) == 0 {
		return
	}
	path := "connections." + key
	if len(conn.ApprovalOperations) == 0 || len(conn.ApprovalReviewers) == 0 {
		c.errf(path+".approval_operations", "configure both approval_operations and approval_reviewers")
	}
	for _, op := range conn.ApprovalOperations {
		if (adapter.Kind != "tracker" && adapter.Kind != "code_host") || !slices.Contains(adapter.Operations, op) || strings.HasSuffix(op, ".read") {
			c.errf(path+".approval_operations", "%q must be a supported gateway write operation", op)
		}
	}
	for _, name := range conn.ApprovalReviewers {
		if strings.TrimSpace(name) != name || name == "" || strings.HasPrefix(name, "system:") {
			c.errf(path+".approval_reviewers", "expected a non-system Kubernetes username")
		}
	}
	for _, ap := range o.AccessProfiles {
		if g := ap.GitHub; g != nil && g.Connection == key && g.Delivery == access.DeliverySandbox {
			c.errf(path+".approval_operations", "protected GitHub connections require platform credential delivery")
			break
		}
	}
}
