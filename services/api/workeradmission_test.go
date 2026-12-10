package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/store"
)

func TestWorkerAdmissionRejectsAmbiguousPolicyBeforeStore(t *testing.T) {
	s := new(server)
	q := &seatReq{seat: &store.Seat{}, hasGen: true}
	for name, fields := range map[string]string{
		"duplicate policy":       `"execution_policy":{},"execution_policy":{}`,
		"case alias":             `"EXECUTION_POLICY":{}`,
		"unknown task field":     `"execution_polcy":{}`,
		"duplicate nested field": `"execution_policy":{"tool_names":[],"tool_names":[]}`,
		"nested case alias":      `"execution_policy":{"MEMORY_STORES":[]}`,
		"unknown policy field":   `"execution_policy":{"stores":[]}`,
		"null policy":            `"execution_policy":null`,
		"null stores":            `"execution_policy":{"memory_stores":null}`,
	} {
		task := `{"prompt":"work",` + fields + `}`
		for _, route := range []struct {
			path   string
			body   string
			handle seatHandler
		}{
			{runtimeapi.PathTaskRuns, `{"request_id":"r","prompt":"work",` + fields + `}`, s.createTaskRun},
			{runtimeapi.PathElasticTeams, `{"request_id":"r","workers":[{"name":"w","template":"reader","task":` + task + `}]}`, s.createElasticTeam},
		} {
			t.Run(name+route.path, func(t *testing.T) {
				rec := httptest.NewRecorder()
				route.handle(rec, httptest.NewRequest(http.MethodPost, route.path, strings.NewReader(route.body)), q)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status %d, want 400", rec.Code)
				}
			})
		}
	}
}

func TestWorkerAdmissionAcceptsExistingElasticWireFormat(t *testing.T) {
	team := runtimeapi.ElasticTeamRequest{RequestID: "r", Workers: []runtimeapi.ElasticWorkerRequest{{
		Name: "w", Template: "reader", Task: runtimeapi.TaskRunRequest{Prompt: "work", ExecutionPolicy: &runtimeapi.TaskExecutionPolicy{}},
	}}}
	raw, err := json.Marshal(team)
	if err != nil {
		t.Fatal(err)
	}
	var got runtimeapi.ElasticTeamRequest
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, runtimeapi.PathElasticTeams, strings.NewReader(string(raw)))
	if !decodeWorkerAdmission(rec, req, expandTeamSchema, &got) || got.Workers[0].Task.ExecutionPolicy == nil {
		t.Fatalf("decode valid team %s: %s", raw, rec.Body.String())
	}
}

func TestLegacyTaskAdmissionKeepsTimeoutDefault(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, runtimeapi.PathTaskRuns, strings.NewReader(`{"request_id":"r","prompt":"work","timeout_seconds":0}`))
	var got runtimeapi.TaskRunRequest
	if !decodeWorkerAdmission(rec, req, startTaskSchema, &got) || got.ExecutionPolicy != nil {
		t.Fatalf("decode legacy task: %s", rec.Body.String())
	}
}
