package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ModelSelection 是本轮选中的「来源 + provider + 模型」三元组。Source 是 cdx
// 内部的配置来源 ID（基础配置为 base，profile 为 <name>），只随 cdx 自己的 RPC
// 信封传递，绝不写进发给 Codex 的 params；旧调用可以留空。完整的条件仍是
// provider 与 model 非空。
type ModelSelection struct {
	Source   string
	Provider string
	Model    string
}

const resumeTimeout = 30 * time.Second

func (s *ModelSelection) complete() bool {
	return s != nil && s.Provider != "" && s.Model != ""
}

// RPCWithModelSelection 调用 app-server。带来源的选择会先按来源解析模型层：
// thread/start 与 thread/resume 在调用前把模型层注入 config；turn/start 本身不注入，
// 只在 app-server 重启后的 thread not found 恢复路径中使用同一模型层。任何模型层
// 解析失败都在第一次 RPC 前返回错误。没有来源的旧调用保持原行为。
func (k *Kernel) RPCWithModelSelection(ctx context.Context, method string, params json.RawMessage, timeout time.Duration, selection *ModelSelection) (json.RawMessage, error) {
	if k.rpcCall == nil {
		return nil, codedErr("unavailable", "app-server 不可用")
	}
	var layer map[string]any
	if selection.complete() && selection.Source != "" && isModelLayerMethod(method) {
		var lerr error
		layer, lerr = k.modelConfigLayer(ctx, *selection)
		if lerr != nil {
			return nil, lerr
		}
	}
	switch method {
	case "thread/start":
		if layer != nil {
			injected, ierr := injectModelLayer(params, layer, *selection)
			if ierr != nil {
				return nil, ierr
			}
			params = injected
		}
		return k.rpcCall(ctx, method, params, timeout)
	case "thread/resume":
		if layer != nil {
			injected, ierr := injectModelLayer(params, layer, *selection)
			if ierr != nil {
				return nil, ierr
			}
			params = injected
		}
		return k.callVerifiedResume(ctx, method, params, timeout)
	}
	raw, err := k.rpcCall(ctx, method, params, timeout)
	if err == nil || method != "turn/start" || !strings.Contains(err.Error(), "thread not found") {
		return raw, err
	}
	var p map[string]any
	if json.Unmarshal(params, &p) != nil {
		return raw, err
	}
	threadID := str(p["threadId"])
	if threadID == "" {
		return raw, err
	}
	resumeParams := map[string]any{"threadId": threadID}
	if selection.complete() {
		resumeParams["model"] = selection.Model
		resumeParams["modelProvider"] = selection.Provider
	}
	if layer != nil {
		resumeParams["config"] = layer
	}
	if _, rerr := k.callVerifiedResume(ctx, "thread/resume", resumeParams, resumeTimeout); rerr != nil {
		if selection.complete() {
			return raw, rerr
		}
		return raw, err
	}
	return k.rpcCall(ctx, method, params, timeout)
}

func isModelLayerMethod(method string) bool {
	return method == "thread/start" || method == "thread/resume" || method == "turn/start"
}

// injectModelLayer 把来源的模型层合并进 thread params 的 config：保留调用者已有
// 的其它 config 键与其它 provider 定义，只覆盖模型相关键和选中的 provider。顶层
// model/modelProvider 也按选择同步，保证 Codex 与 cdx 校验使用同一对值。
func injectModelLayer(params json.RawMessage, layer map[string]any, selection ModelSelection) (json.RawMessage, error) {
	p := map[string]any{}
	trimmed := bytes.TrimSpace(params)
	if len(trimmed) > 0 && string(trimmed) != "null" {
		if err := json.Unmarshal(trimmed, &p); err != nil {
			return nil, fmt.Errorf("RPC params 必须是 JSON 对象")
		}
	}
	cfg := map[string]any{}
	if existing, ok := p["config"].(map[string]any); ok {
		for key, value := range existing {
			cfg[key] = value
		}
	}
	for key, value := range layer {
		if key == "model_providers" {
			merged := map[string]any{}
			if existing, ok := cfg["model_providers"].(map[string]any); ok {
				for id, def := range existing {
					merged[id] = def
				}
			}
			if providers, ok := value.(map[string]any); ok {
				for id, def := range providers {
					merged[id] = def
				}
			}
			cfg[key] = merged
			continue
		}
		cfg[key] = value
	}
	p["config"] = cfg
	p["model"] = selection.Model
	p["modelProvider"] = selection.Provider
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// callVerifiedResume 调用 thread/resume；请求里带 modelProvider 时，只有响应明确返回
// 同一个 provider 才算成功，否则返回同时包含请求值与响应值的错误。
func (k *Kernel) callVerifiedResume(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	raw, err := k.rpcCall(ctx, method, params, timeout)
	if err != nil {
		return raw, err
	}
	requested := resumeRequestedProvider(params)
	if requested == "" {
		return raw, nil
	}
	if got := resumeResponseProvider(raw); got != requested {
		return nil, resumeProviderError(requested, got)
	}
	return raw, nil
}

func resumeRequestedProvider(params any) string {
	switch p := params.(type) {
	case map[string]any:
		return str(p["modelProvider"])
	case json.RawMessage:
		var obj map[string]any
		if json.Unmarshal(p, &obj) != nil {
			return ""
		}
		return str(obj["modelProvider"])
	default:
		data, err := json.Marshal(params)
		if err != nil {
			return ""
		}
		var obj map[string]any
		if json.Unmarshal(data, &obj) != nil {
			return ""
		}
		return str(obj["modelProvider"])
	}
}

func resumeResponseProvider(raw json.RawMessage) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	return str(obj["modelProvider"])
}

func resumeProviderError(want, got string) error {
	if got == "" {
		return fmt.Errorf("thread/resume 响应缺少 modelProvider：请求 %q，响应 %q", want, got)
	}
	return fmt.Errorf("thread/resume 响应的 modelProvider 与请求不一致：请求 %q，响应 %q", want, got)
}
