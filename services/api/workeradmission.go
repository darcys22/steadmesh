package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/google/jsonschema-go/jsonschema"
)

var (
	startTaskSchema  = compileWorkerAdmission(runtimeapi.StartTaskHTTPSchema)
	expandTeamSchema = compileWorkerAdmission(runtimeapi.ExpandTeamHTTPSchema)
)

func compileWorkerAdmission(raw string) *jsonschema.Resolved {
	schema, err := runtimeapi.CompileToolArguments(raw)
	if err != nil {
		panic(err)
	}
	return schema
}

func decodeWorkerAdmission(w http.ResponseWriter, r *http.Request, schema *jsonschema.Resolved, dest any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil || runtimeapi.ValidateToolArguments(schema, raw) != nil || json.Unmarshal(raw, dest) != nil {
		writeError(w, http.StatusBadRequest, "invalid", "invalid worker admission request")
		return false
	}
	return true
}
