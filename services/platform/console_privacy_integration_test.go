//go:build integration

package platform_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/connectors"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/platform"
)

func TestConsolePrivateConversationReviewOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		name := "review disabled"
		if enabled {
			name = "trusted review enabled"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnvWith(t, true, func(o *platform.Options) { o.ConsoleReviewPrivateChats = enabled })
			e.sync(orgfixture.Spec())
			rep := e.seat("rep_a")
			e.comm.Events <- connectors.InboundEvent{
				EventID: "private-1", AccountID: orgfixture.Account, UserID: orgfixture.UserA,
				ChannelID: "D-ALICE", Text: "private conversation body",
			}
			if err := <-e.comm.Accepted(); err != nil {
				t.Fatal(err)
			}
			d := rep.next()
			if d == nil {
				t.Fatal("no human message")
			}
			rep.mustTool("messages.reply", map[string]any{"message_id": d.Message.MessageID, "body": "private response body"})
			rep.ack(d)
			listPath := runtimeapi.PathConsoleOrgs + "/" + e.org + "/conversations"
			var convs runtimeapi.ConsoleConversationList
			e.console(listPath, &convs)
			seen := false
			for _, c := range convs.Conversations {
				if c.ID == d.Message.ConversationID {
					seen = true
				}
			}
			if seen != enabled {
				t.Fatalf("private conversation list visibility=%v wanted %v", seen, enabled)
			}
			detailPath := runtimeapi.PathConsoleConversations + d.Message.ConversationID
			status, raw := e.request("GET", detailPath, consoleToken, nil, nil)
			if enabled {
				if status != http.StatusOK || !strings.Contains(string(raw), "private conversation body") {
					t.Fatalf("authorised private review: %d %s", status, raw)
				}
			} else {
				if status != http.StatusNotFound || strings.Contains(string(raw), "private conversation body") {
					t.Fatalf("private review leaked: %d %s", status, raw)
				}
			}
			_, activity := e.request("GET", runtimeapi.PathConsoleOrgs+"/"+e.org+"/activity", consoleToken, nil, nil)
			if strings.Contains(string(activity), "private conversation body") != enabled {
				t.Fatalf("private activity visibility: %s", activity)
			}
			status, raw = e.request("GET", runtimeapi.PathConsoleExecutions+d.ExecutionID, consoleToken, nil, nil)
			if enabled && status != http.StatusOK || !enabled && status != http.StatusNotFound {
				t.Fatalf("execution private=%v: %d %s", enabled, status, raw)
			}
			var runList runtimeapi.ConsoleExecutionList
			e.console(runtimeapi.PathConsoleOrgs+"/"+e.org+"/executions", &runList)
			encoded, _ := json.Marshal(runList)
			if strings.Contains(string(encoded), "private conversation body") != enabled {
				t.Fatalf("execution summaries private=%v: %s", enabled, encoded)
			}
			// Seat identity never grants operator review, even when enabled.
			if status, _ := e.request("GET", detailPath, rep.token, nil, nil); status != http.StatusUnauthorized {
				t.Fatalf("seat token accepted on private operator endpoint: %d", status)
			}
		})
	}
}
