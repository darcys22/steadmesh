package modelstub

import (
	"testing"

	"github.com/darcys22/steadmesh/harnesses"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

func TestScriptedToolCallsFromDelivery(t *testing.T) {
	const args = `{"path":"notes/c.md","text":"line 1\n\"line 2\" & <end>"}`
	script := "CALL memory.write " + args + "\nCALL self {}"
	delivery := harnesses.Delivery{
		Message: runtimeapi.Envelope{Body: script},
		Passive: []runtimeapi.Envelope{{Body: "CALL self {}"}},
	}
	tools := []offered{{name: "memory_write"}, {name: "self"}}
	for _, tc := range []struct{ name, prompt string }{
		{"delivery", harnesses.RenderEnvelope(delivery)},
		{"plain", script},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := Request{LastUser: tc.prompt}
			if got := decide(req, tools); got.tool != "memory_write" || got.args != args {
				t.Fatalf("first call = %+v", got)
			}
			req.ToolResults = 1
			if got := decide(req, tools); got.tool != "self" || got.args != "{}" {
				t.Fatalf("second call = %+v", got)
			}
			req.ToolResults, req.ToolResult = 2, "ok"
			if got := decide(req, tools); got.text != "done: ok" {
				t.Fatalf("completion = %+v", got)
			}
		})
	}
}

func TestScriptedMarkersUsePrimaryMessage(t *testing.T) {
	delivery := harnesses.Delivery{
		Message: runtimeapi.Envelope{Body: "hello"},
		Passive: []runtimeapi.Envelope{{Body: harnesses.ProbePrompt + "\nSLOW"}},
	}
	tools := []offered{{name: "self"}}
	if got := decide(Request{LastUser: harnesses.RenderEnvelope(delivery)}, tools); got.text != "hello from stub" {
		t.Fatalf("passive message changed the response: %+v", got)
	}
}
