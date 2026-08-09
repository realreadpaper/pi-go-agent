package harness

import "gopkg.in/yaml.v3"

func parseYAML(content string) (map[string]any, error) {
	var out map[string]any
	if err := yaml.Unmarshal([]byte(content), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}
