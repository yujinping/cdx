package workbuddy

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

const dsmlBar = "\uff5c"

var (
	dsmlCallsOpen      = "<" + dsmlBar + "DSML" + dsmlBar + "function_calls>"
	dsmlCallsClose     = "</" + dsmlBar + "DSML" + dsmlBar + "function_calls>"
	dsmlInvokeOpen     = "<" + dsmlBar + "DSML" + dsmlBar + "invoke "
	dsmlInvokeClose    = "</" + dsmlBar + "DSML" + dsmlBar + "invoke>"
	dsmlParamOpen      = "<" + dsmlBar + "DSML" + dsmlBar + "parameter "
	dsmlParamClose     = "</" + dsmlBar + "DSML" + dsmlBar + "parameter>"
	dsmlEntityReplacer = strings.NewReplacer("&quot;", "\"", "&#39;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&")
)

type dsmlOutput struct {
	text     string
	toolName string
	args     string
	isTool   bool
}

type dsmlDecoder struct {
	buffer string
}

func (d *dsmlDecoder) push(input string, finalize bool) []dsmlOutput {
	d.buffer += input
	var output []dsmlOutput
	for d.buffer != "" {
		if strings.HasPrefix(d.buffer, dsmlCallsOpen) {
			closeAt := strings.Index(d.buffer, dsmlCallsClose)
			if closeAt < 0 {
				if finalize {
					output = append(output, dsmlOutput{text: d.buffer})
					d.buffer = ""
				}
				break
			}
			end := closeAt + len(dsmlCallsClose)
			block := d.buffer[:end]
			if calls, ok := parseDSMLBlock(block); ok {
				d.buffer = d.buffer[end:]
				for _, call := range calls {
					output = append(output, dsmlOutput{toolName: call.name, args: call.args, isTool: true})
				}
			} else {
				d.buffer = d.buffer[end:]
				output = append(output, dsmlOutput{text: block})
			}
			continue
		}
		if openAt := strings.Index(d.buffer, dsmlCallsOpen); openAt > 0 {
			output = append(output, dsmlOutput{text: d.buffer[:openAt]})
			d.buffer = d.buffer[openAt:]
			continue
		}
		if finalize {
			output = append(output, dsmlOutput{text: d.buffer})
			d.buffer = ""
			break
		}
		keep := partialPrefixLen(d.buffer, dsmlCallsOpen)
		flush := len(d.buffer) - keep
		if flush > 0 {
			output = append(output, dsmlOutput{text: d.buffer[:flush]})
			d.buffer = d.buffer[flush:]
		}
		break
	}
	return output
}

func partialPrefixLen(value, marker string) int {
	maximum := len(marker) - 1
	if maximum > len(value) {
		maximum = len(value)
	}
	for start := 0; start < len(value); start++ {
		if start > 0 && !utf8.RuneStart(value[start]) {
			continue
		}
		suffix := value[start:]
		if len(suffix) <= maximum && strings.HasPrefix(marker, suffix) {
			return len(suffix)
		}
	}
	return 0
}

type dsmlCall struct {
	name string
	args string
}

func parseDSMLBlock(block string) ([]dsmlCall, bool) {
	if !strings.HasPrefix(block, dsmlCallsOpen) || !strings.HasSuffix(block, dsmlCallsClose) {
		return nil, false
	}
	remaining := strings.TrimPrefix(block, dsmlCallsOpen)
	remaining = strings.TrimSuffix(remaining, dsmlCallsClose)
	var calls []dsmlCall
	for {
		start := strings.Index(remaining, dsmlInvokeOpen)
		if start < 0 {
			break
		}
		remaining = remaining[start:]
		tagEnd := strings.IndexByte(remaining, '>')
		if tagEnd < 0 {
			return nil, false
		}
		name, ok := xmlAttribute(remaining[:tagEnd], "name")
		if !ok {
			return nil, false
		}
		contentStart := tagEnd + 1
		end := strings.Index(remaining[contentStart:], dsmlInvokeClose)
		if end < 0 {
			return nil, false
		}
		content := remaining[contentStart : contentStart+end]
		args, ok := parseDSMLParameters(content)
		if !ok {
			return nil, false
		}
		calls = append(calls, dsmlCall{name: name, args: args})
		remaining = remaining[contentStart+end+len(dsmlInvokeClose):]
	}
	return calls, len(calls) > 0
}

func parseDSMLParameters(content string) (string, bool) {
	values := make(map[string]any)
	remaining := content
	for {
		start := strings.Index(remaining, dsmlParamOpen)
		if start < 0 {
			break
		}
		remaining = remaining[start:]
		tagEnd := strings.IndexByte(remaining, '>')
		if tagEnd < 0 {
			return "", false
		}
		tag := remaining[:tagEnd]
		name, ok := xmlAttribute(tag, "name")
		if !ok {
			return "", false
		}
		stringValue, _ := xmlAttribute(tag, "string")
		contentStart := tagEnd + 1
		end := strings.Index(remaining[contentStart:], dsmlParamClose)
		if end < 0 {
			return "", false
		}
		raw := dsmlEntityReplacer.Replace(remaining[contentStart : contentStart+end])
		var value any = raw
		if stringValue != "true" {
			var decoded any
			if json.Unmarshal([]byte(raw), &decoded) == nil {
				value = decoded
			}
		}
		values[name] = value
		remaining = remaining[contentStart+end+len(dsmlParamClose):]
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

func xmlAttribute(tag, name string) (string, bool) {
	needle := name + `="`
	start := strings.Index(tag, needle)
	if start < 0 {
		return "", false
	}
	start += len(needle)
	end := strings.IndexByte(tag[start:], '"')
	if end < 0 {
		return "", false
	}
	return tag[start : start+end], true
}
