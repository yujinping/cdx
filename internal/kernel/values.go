package kernel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// JSON 宽松取值辅助函数：内核与 Web 适配层各持一份，避免相互依赖。

func str(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.RawMessage:
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
		return strings.Trim(string(v), `"`)
	case []byte:
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
		return strings.Trim(string(v), `"`)
	default:
		return fmt.Sprint(v)
	}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.RawMessage:
		return string(x) == "true"
	case string:
		return x == "true"
	default:
		return false
	}
}

func intOf(v any) int {
	switch x := v.(type) {
	case json.RawMessage:
		var f float64
		if json.Unmarshal(x, &f) == nil {
			return int(f)
		}
		var n int
		if json.Unmarshal(x, &n) == nil {
			return n
		}
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

func clampInt(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
