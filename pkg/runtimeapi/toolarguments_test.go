package runtimeapi

import (
	"encoding/json"
	"testing"
)

func TestToolArgumentsPreserveExactNumbers(t *testing.T) {
	schema, err := CompileToolArguments(`{"type":"object","properties":{"id":{"type":"integer","minimum":9007199254740994}},"required":["id"],"additionalProperties":false}`)
	if err != nil {
		t.Fatal(err)
	}
	// Schema limits are binary64-representable, but input values remain exact.
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"id":9007199254740995}`, true},
		{`{"id":9007199254740993}`, false},
		{`{"id":1e99999999}`, false},
		{`{"id":9007199254740995,"id":0}`, false},
	} {
		if err := ValidateToolArguments(schema, json.RawMessage(tc.raw)); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.raw, err)
		}
	}
}
