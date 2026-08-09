package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// validateToolArguments validates tool call arguments against the tool's JSON
// schema. It performs best-effort type coercion and returns a descriptive error
// when validation fails. This mirrors the pi-ai validateToolArguments behavior
// for the subset of JSON Schema features the agent uses.
func validateToolArguments(tool AgentTool, args map[string]any) (map[string]any, error) {
	cloned := cloneMap(args)
	coerced := coerceWithSchema(cloned, tool.Parameters)
	if coercedMap, ok := coerced.(map[string]any); ok {
		cloned = coercedMap
	}
	if err := checkSchema(cloned, tool.Parameters); err != nil {
		argsJSON, _ := json.MarshalIndent(args, "", "  ")
		return nil, fmt.Errorf("Validation failed for tool %q:\n%s\n\nReceived arguments:\n%s", tool.Name, err, string(argsJSON))
	}
	return cloned, nil
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func coerceWithSchema(value any, schema map[string]any) any {
	if schema == nil {
		return value
	}
	types := schemaTypes(schema)
	if len(types) > 0 {
		value = coercePrimitive(value, types)
	}
	if contains(types, "object") {
		if m, ok := value.(map[string]any); ok {
			if props, ok := schema["properties"].(map[string]any); ok {
				for k, propSchema := range props {
					if pv, exists := m[k]; exists {
						if ps, ok := propSchema.(map[string]any); ok {
							m[k] = coerceWithSchema(pv, ps)
						}
					}
				}
			}
		}
	}
	if contains(types, "array") {
		if arr, ok := value.([]any); ok {
			if items, ok := schema["items"].(map[string]any); ok {
				for i := range arr {
					arr[i] = coerceWithSchema(arr[i], items)
				}
			}
		}
	}
	return value
}

func schemaTypes(schema map[string]any) []string {
	switch t := schema["type"].(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, v := range t {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func coercePrimitive(value any, types []string) any {
	for _, t := range types {
		if matchesType(value, t) {
			return value
		}
	}
	for _, t := range types {
		switch t {
		case "number", "integer":
			switch v := value.(type) {
			case string:
				if v != "" {
					var f float64
					if _, err := fmt.Sscanf(v, "%g", &f); err == nil {
						return f
					}
				}
			case bool:
				if v {
					return 1
				}
				return 0
			}
		case "boolean":
			switch v := value.(type) {
			case string:
				if v == "true" {
					return true
				}
				if v == "false" {
					return false
				}
			case float64:
				if v == 1 {
					return true
				}
				if v == 0 {
					return false
				}
			}
		case "string":
			switch v := value.(type) {
			case float64:
				return fmt.Sprintf("%g", v)
			case bool:
				return fmt.Sprintf("%v", v)
			}
		}
	}
	return value
}

func matchesType(value any, t string) bool {
	switch t {
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		f, ok := value.(float64)
		return ok && f == float64(int64(f))
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "null":
		return value == nil
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func checkSchema(value any, schema map[string]any) error {
	if schema == nil {
		return nil
	}
	types := schemaTypes(schema)
	if len(types) > 0 {
		matched := false
		for _, t := range types {
			if matchesType(value, t) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("expected type %s, got %T", strings.Join(types, " or "), value)
		}
	}
	if contains(types, "object") {
		m, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		if required, ok := schema["required"].([]any); ok {
			for _, r := range required {
				rs, _ := r.(string)
				if _, exists := m[rs]; !exists {
					return fmt.Errorf("missing required property %q", rs)
				}
			}
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			for k, propSchema := range props {
				if pv, exists := m[k]; exists {
					if ps, ok := propSchema.(map[string]any); ok {
						if err := checkSchema(pv, ps); err != nil {
							return fmt.Errorf("%s: %w", k, err)
						}
					}
				}
			}
		}
	}
	if contains(types, "array") {
		if arr, ok := value.([]any); ok {
			if items, ok := schema["items"].(map[string]any); ok {
				for i := range arr {
					if err := checkSchema(arr[i], items); err != nil {
						return fmt.Errorf("item %d: %w", i, err)
					}
				}
			}
		}
	}
	return nil
}
