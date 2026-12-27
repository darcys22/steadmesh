//go:build integration

package platform_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/platform"
)

func collaborationConsoleSpec() spec.OrganizationSpec {
	sp := orgfixture.Spec()
	team := sp.Teams["engineering"]
	team.SharedMemory["engineering"] = []string{"read", "search", "write", "revise", "archive", "history"}
	sp.Teams["engineering"] = team
	audit := sp.Seats["engineer"]
	audit.Teams = nil
	audit.PersonalMemory = "audit_personal"
	sp.Seats["audit_seat"] = audit
	sp.MemoryStores["payroll"] = spec.MemoryStore{}
	sp.MemoryStores["audit_personal"] = spec.MemoryStore{}
	sp.Grants["audit_project"] = spec.Grant{Subject: "seat:audit_seat", Resource: "memory:payroll",
		Operations: []string{"read", "search", "write", "revise", "archive", "history"}}
	sp.FlowCompartments = map[string]string{
		"seat:audit_seat": "payroll", "memory:payroll": "payroll", "memory:audit_personal": "payroll",
	}
	return sp
}

func TestConsoleProjectBoardAndMemory(t *testing.T) {
	for _, extra := range []bool{false, true} {
		name := "default_compartment"
		if extra {
			name = "explicit_classified_compartment"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnvWith(t, true, func(o *platform.Options) {
				if extra {
					o.ConsoleProjectCompartments = []string{"payroll"}
				}
			})
			sp := collaborationConsoleSpec()
			e.sync(sp)
			base := runtimeapi.PathConsoleOrgs + "/" + e.org
			lead, eng, audit := e.seat("lead"), e.seat("engineer"), e.seat("audit_seat")
			board := func(s *seat, key, title, body string) string {
				return s.mustTool("board.post", map[string]any{"store": key, "request_id": uuid.NewString(), "subject": title, "body": body})["thread_id"].(string)
			}
			r := board(lead, "engineering", "Engineering discussion", "Public coordination")
			reply := eng.mustTool("board.reply", map[string]any{"thread_id": r, "request_id": uuid.NewString(), "body": "Karpenter telemetry"})["post_id"].(string)
			secondReply := lead.mustTool("board.reply", map[string]any{"thread_id": r, "request_id": uuid.NewString(), "body": "Second reply"})["post_id"].(string)
			classified := board(audit, "payroll", "Paycheck coordination", "Confidential payroll discussion")

			writeNote := func(s *seat, key, path, body string) string {
				return s.mustTool("memory.write", map[string]any{"store": key, "path": path, "text": body})["record_id"].(string)
			}
			note := writeNote(lead, "engineering", "notes/scheduling.md", "First draft")
			eng.mustTool("memory.write", map[string]any{"store": "engineering", "path": "notes/scheduling.md", "text": "Second version Karpenter",
				"expected_revision": 1})
			secondNote := writeNote(eng, "engineering", "notes/benchmark.md", "Queue measurements")
			private := writeNote(lead, "lead", "notes/private.md", "Private coordination")
			classifiedPersonal := writeNote(audit, "audit_personal", "notes/payroll_private.md", "Private payroll")
			classifiedNote := writeNote(audit, "payroll", "notes/payroll.md", "Confidential payroll record")
			archived := writeNote(lead, "engineering", "notes/archived.md", "Archived history")
			lead.mustTool("memory.archive", map[string]any{"record_id": archived, "expected_revision": 1})
			work := lead.mustTool("work.create", map[string]any{"store": "engineering", "objective": "Task is not a note"})
			workRecord := lead.mustTool("memory.read", map[string]any{"store": "engineering", "path": work["path"]})["record_id"].(string)
			audit.mustTool("work.create", map[string]any{"store": "payroll", "objective": "Confidential payroll task"})
			var workPage runtimeapi.ConsoleWorkList
			e.console(base+"/work", &workPage)
			foundClassifiedWork := false
			for _, item := range workPage.Work {
				if item.Store == "payroll" {
					foundClassifiedWork = true
				}
			}
			if foundClassifiedWork != extra {
				t.Fatalf("classified tasks scope: %+v", workPage)
			}

			var boardPage runtimeapi.ConsoleBoardPage
			e.console(base+"/board", &boardPage)
			wantBoards := 1
			if extra {
				wantBoards++
			}
			if len(boardPage.Posts) != wantBoards || slices.Contains(boardPage.Stores, "payroll") != extra || slices.Contains(boardPage.Stores, "lead") || slices.Contains(boardPage.Stores, "audit_personal") {
				t.Fatalf("board list scope: %+v", boardPage)
			}
			e.console(base+"/board?store=engineering&query=Karpenter+telemetry", &boardPage)
			if len(boardPage.Posts) != 1 || boardPage.Posts[0].ID != reply || boardPage.Posts[0].ThreadID != r || (!strings.Contains(boardPage.Posts[0].Body, "Karpenter") || strings.Contains(boardPage.Posts[0].Body, "<b>")) {
				t.Fatalf("reply search: %+v", boardPage)
			}
			var thread runtimeapi.ConsoleBoardPage
			e.console(base+"/board/"+r+"?limit=1", &thread)
			if thread.Thread == nil || thread.Thread.ID != r || thread.Thread.Body != "Public coordination" || len(thread.Posts) != 1 ||
				thread.Posts[0].ID != reply || thread.NextCursor == "" {
				t.Fatalf("thread first page: %+v", thread)
			}
			e.console(base+"/board/"+r+"?limit=1&cursor="+url.QueryEscape(thread.NextCursor), &thread)
			if len(thread.Posts) != 1 || thread.Posts[0].ID != secondReply || thread.NextCursor != "" {
				t.Fatalf("thread second page: %+v", thread)
			}
			// A reply ID is not a thread root.
			if code, _ := e.request("GET", base+"/board/"+reply, consoleToken, nil, nil); code != http.StatusNotFound {
				t.Fatalf("reply as thread returned %d", code)
			}
			// Exact store, classified direct thread and search use the same scope.
			wantClassified := http.StatusNotFound
			if extra {
				wantClassified = http.StatusOK
			}
			for _, path := range []string{"/board?store=payroll", "/board/" + classified, "/memory?store=payroll", "/memory/" + classifiedNote, "/memory/" + classifiedNote + "?revision=1"} {
				if code, body := e.request("GET", base+path, consoleToken, nil, nil); code != wantClassified {
					t.Fatalf("%s: %d %s", path, code, body)
				}
			}
			e.console(base+"/board?query=Confidential+payroll", &boardPage)
			if got := len(boardPage.Posts) != 0; got != extra {
				t.Fatalf("classified search: %+v", boardPage)
			}

			var mem runtimeapi.ConsoleMemoryPage
			e.console(base+"/memory", &mem)
			wantNotes := 2
			if extra {
				wantNotes++
			}
			if len(mem.Records) != wantNotes || slices.Contains(mem.Stores, "payroll") != extra {
				t.Fatalf("memory scope: %+v", mem)
			}
			for _, item := range mem.Records {
				if item.Text != "" || strings.Contains(item.Snippet, "Task is not a note") {
					t.Fatalf("list exposed body or task: %+v", item)
				}
			}
			e.console(base+"/memory?store=engineering&limit=1", &mem)
			if len(mem.Records) != 1 || mem.Records[0].RecordID != secondNote || mem.NextCursor == "" {
				t.Fatalf("memory first page: %+v", mem)
			}
			e.console(base+"/memory?store=engineering&limit=1&cursor="+url.QueryEscape(mem.NextCursor), &mem)
			if len(mem.Records) != 1 || mem.Records[0].RecordID != note || mem.NextCursor != "" {
				t.Fatalf("memory second page: %+v", mem)
			}
			e.console(base+"/memory?query=Karpenter", &mem)
			if len(mem.Records) != 1 || mem.Records[0].RecordID != note || (!strings.Contains(mem.Records[0].Snippet, "Karpenter") || strings.Contains(mem.Records[0].Snippet, "<b>")) {
				t.Fatalf("memory search: %+v", mem)
			}
			var detail runtimeapi.ConsoleMemoryRecord
			e.console(base+"/memory/"+note, &detail)
			if detail.Revision != 2 || detail.Text != "Second version Karpenter" || detail.Author != "engineer" ||
				len(detail.History) != 2 || detail.History[0].Revision != 2 || detail.History[1].Revision != 1 {
				t.Fatalf("live note: %+v", detail)
			}
			e.console(base+"/memory/"+note+"?revision=1", &detail)
			if detail.Revision != 1 || detail.Text != "First draft" || detail.Author != "lead" || len(detail.History) != 2 {
				t.Fatalf("historic note: %+v", detail)
			}
			for _, path := range []string{"/memory?store=lead", "/memory?store=audit_personal", "/memory/" + private,
				"/memory/" + classifiedPersonal + "?revision=1", "/memory/" + archived, "/memory/" + archived + "?revision=1",
				"/memory/" + workRecord, "/memory/" + note + "?revision=999"} {
				if code, b := e.request("GET", base+path, consoleToken, nil, nil); code != http.StatusNotFound {
					t.Fatalf("inaccessible record %s: %d %s", path, code, b)
				}
			}
			for _, path := range []string{"/board?cursor=!", "/memory?cursor=!", "/memory/" + note + "?revision=-1", "/board?limit=bad"} {
				if code, b := e.request("GET", base+path, consoleToken, nil, nil); code != http.StatusBadRequest {
					t.Fatalf("invalid query %s: %d %s", path, code, b)
				}
			}
			for _, path := range []string{"/board", "/board/" + r, "/memory", "/memory/" + note} {
				for _, tok := range []string{"", controllerToken, "tok-lead"} {
					if code, _ := e.request("GET", base+path, tok, nil, nil); code != http.StatusUnauthorized {
						t.Fatalf("non-console GET %s: %d", path, code)
					}
				}
				if code, _ := e.request("POST", base+path, consoleToken, nil, struct{}{}); code < 400 {
					t.Fatalf("console mutation %s: %d", path, code)
				}
			}
			// A live second organisation cannot read IDs from the first.
			raw, _ := json.Marshal(orgfixture.Compile(t, sp))
			code, b := e.request("POST", runtimeapi.PathInternalSync, controllerToken, nil,
				runtimeapi.SyncRequest{Namespace: "other", Key: "acme", SourceUID: "other", Manifest: raw})
			if code != http.StatusOK {
				t.Fatalf("second org sync: %d %s", code, b)
			}
			var other runtimeapi.SyncResponse
			_ = json.Unmarshal(b, &other)
			for _, path := range []string{"/board/" + r, "/memory/" + note, "/memory/" + note + "?revision=1"} {
				if code, b := e.request("GET", runtimeapi.PathConsoleOrgs+"/"+other.OrganizationID+path, consoleToken, nil, nil); code != http.StatusNotFound {
					t.Fatalf("cross-org id: %d %s", code, b)
				}
			}
			// Missing pinned policy fails closed even if the store is active.
			conn, err := pgx.Connect(context.Background(), e.dbURL)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close(context.Background())
			if _, err := conn.Exec(context.Background(), `DELETE FROM resource_flow_compartments WHERE organization_id = $1 AND resource = 'memory:engineering'`, e.org); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/board?store=engineering", "/board/" + r, "/memory?store=engineering", "/memory/" + note} {
				if code, b := e.request("GET", base+path, consoleToken, nil, nil); code != http.StatusNotFound {
					t.Fatalf("missing pinned policy: %d %s", code, b)
				}
			}
			if _, err := conn.Exec(context.Background(), `INSERT INTO resource_flow_compartments (organization_id, resource, compartment) VALUES ($1, 'memory:engineering', '')`, e.org); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec(context.Background(), `UPDATE memory_stores SET retired_at = now() WHERE organization_id = $1 AND key = 'engineering'`, e.org); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/board?store=engineering", "/board/" + r, "/memory?store=engineering", "/memory/" + note, "/memory/" + note + "?revision=1"} {
				if code, b := e.request("GET", base+path, consoleToken, nil, nil); code != http.StatusNotFound {
					t.Fatalf("retired store: %d %s", code, b)
				}
			}
			if _, err := conn.Exec(context.Background(), `UPDATE organizations SET deleted_at = now() WHERE id = $1`, e.org); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"/board", "/board/" + classified, "/memory", "/memory/" + classifiedNote} {
				if code, b := e.request("GET", base+path, consoleToken, nil, nil); code != http.StatusNotFound {
					t.Fatalf("deleted organisation: %d %s", code, b)
				}
			}

		})
	}
}

func TestConsoleProjectViewsAreDisabledWithoutConsoleIdentity(t *testing.T) {
	e := newEnv(t)
	e.sync(orgfixture.Spec())
	base := runtimeapi.PathConsoleOrgs + "/" + e.org
	for _, p := range []string{"/board", "/board/" + uuid.NewString(), "/memory", "/memory/" + uuid.NewString()} {
		if code, _ := e.request("GET", base+p, consoleToken, nil, nil); code != http.StatusNotFound {
			t.Fatalf("disabled console route %s returned %d", p, code)
		}
	}
}
