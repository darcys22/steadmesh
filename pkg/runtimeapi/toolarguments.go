package runtimeapi

import (
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// MaxToolArgumentBytes bounds the complete argument object at the trust boundary.
const MaxToolArgumentBytes = 1 << 20

// CompileToolArguments compiles a platform-owned input schema. The schema must
// never come from the caller. No external reference loader is installed.
func CompileToolArguments(raw string) (*jsonschema.Resolved, error) {
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		return nil, err
	}
	return schema.Resolve(nil)
}

// ValidateToolArguments rejects ambiguous JSON before validating it against a
// trusted schema. It does not mutate the request or apply schema defaults.
func ValidateToolArguments(schema *jsonschema.Resolved, raw json.RawMessage) error {
	if schema == nil {
		return fmt.Errorf("missing trusted input schema")
	}
	v, err := decodeBoundedJSONNumbers(raw, MaxToolArgumentBytes, true)
	if err != nil {
		return err
	}
	if _, ok := v.(map[string]any); !ok {
		return fmt.Errorf("arguments must be an object")
	}
	return schema.Validate(v)
}
