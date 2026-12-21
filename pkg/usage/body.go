package usage

import (
	"encoding/json"
	"strings"
)

// bodyUsage is one response's token usage: the last `usage` object in its SSE or
// JSON body, merged over the earlier ones key by key, with the model it names.
func bodyUsage(raw string) map[string]any {
	var found map[string]any
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			line = strings.TrimSpace(line[5:])
		}
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		msg, _ := ev["message"].(map[string]any)
		u, _ := ev["usage"].(map[string]any)
		if len(u) == 0 && msg != nil {
			u, _ = msg["usage"].(map[string]any)
		}
		if len(u) > 0 {
			if found == nil {
				found = map[string]any{}
			}
			for k, v := range u {
				found[k] = v
			}
		}
		model, _ := msg["model"].(string)
		if model == "" {
			model, _ = ev["model"].(string)
		}
		if model != "" {
			if found == nil {
				found = map[string]any{}
			}
			found["model"] = model
		}
	}
	if found == nil {
		return map[string]any{}
	}
	return found
}

func intOf(m map[string]any, k string) int {
	if f, ok := m[k].(float64); ok {
		return int(f)
	}
	return 0
}

// totalsOf is one response's usage as a row of Totals.
func totalsOf(u map[string]any) Totals {
	return Totals{Requests: 1, Input: intOf(u, "input_tokens"), Output: intOf(u, "output_tokens"),
		CacheRead: intOf(u, "cache_read_input_tokens"), CacheWrite: intOf(u, "cache_creation_input_tokens")}
}

func modelOf(u map[string]any) string {
	if m, ok := u["model"].(string); ok && m != "" {
		return m
	}
	return "?"
}
