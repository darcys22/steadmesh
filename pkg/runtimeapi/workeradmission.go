package runtimeapi

// The tool and HTTP creation surfaces share one closed set of worker fields.
// Keep the HTTP defaults accepted by older clients: timeout 0 selects the
// default, and marshaling a nested TaskRunRequest emits an empty request_id.
const (
	workerObject = `{"type":"object","additionalProperties":false,"properties":{`
	workerFields = `
		"prompt":{"type":"string","maxLength":32768},
		"output_schema":{"type":"object","description":"Optional bounded reference-free JSON Schema subset."},
		"execution_policy":{"type":"object","properties":{
			"tool_names":{"type":"array","maxItems":7,"uniqueItems":true,"items":{"type":"string"}},
			"memory_stores":{"type":"array","maxItems":64,"uniqueItems":true,"items":{"type":"string"}}
		},"additionalProperties":false},
		"tool_names":{"type":"array","items":{"type":"string","enum":["memory.stores","memory.list","memory.read","memory.search","memory.history","work.get","work.list"]}},
		"input_files":{"type":"array","maxItems":64,"items":{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"],"additionalProperties":false}},
		"artifact_paths":{"type":"array","maxItems":64,"items":{"type":"string"}}`
	workerRequestID = `"request_id":{"type":"string"},`
	toolTimeout     = `"timeout_seconds":{"type":"integer","minimum":1,"maximum":1200},`
	httpTimeout     = `"timeout_seconds":{"type":"integer","minimum":0,"maximum":1200},`
	workerRequired  = `},"required":["request_id","prompt"]}`
	memberRequired  = `},"required":["prompt"]}`

	teamStart = `{"type":"object","properties":{"request_id":{"type":"string"},"workers":{"type":"array","minItems":1,"maxItems":32,"items":{"type":"object","properties":{"name":{"type":"string","maxLength":80},"template":{"type":"string","maxLength":80},"task":`
	teamEnd   = `},"required":["name","template","task"],"additionalProperties":false}}},"required":["request_id","workers"],"additionalProperties":false}`

	StartTaskToolSchema  = workerObject + workerRequestID + toolTimeout + workerFields + workerRequired
	ExpandTeamToolSchema = teamStart + workerObject + toolTimeout + workerFields + memberRequired + teamEnd
	StartTaskHTTPSchema  = workerObject + workerRequestID + httpTimeout + workerFields + workerRequired
	ExpandTeamHTTPSchema = teamStart + workerObject + `"request_id":{"const":""},` + httpTimeout + workerFields + memberRequired + teamEnd
)
