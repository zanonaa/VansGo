package handlers

// normalizeACPTools accepts both OpenAI's nested function tool and the
// top-level function shape used by the Responses API.
func normalizeACPTools(tools []any) []any {
	out := make([]any, 0, len(tools))
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if tool == nil {
			continue
		}
		if _, ok := tool["function"].(map[string]any); ok {
			out = append(out, tool)
			continue
		}
		if tool["type"] == "function" && tool["name"] != nil {
			function := map[string]any{"name": tool["name"], "parameters": tool["parameters"]}
			if description := tool["description"]; description != nil {
				function["description"] = description
			}
			out = append(out, map[string]any{"type": "function", "function": function})
		}
	}
	return out
}
