package kernel

import (
	"context"
	"encoding/json"
	"time"

	"github.com/yujinping/cdx/internal/appserver"
)

// CallAppServer calls one app-server JSON-RPC method with typed params.
func (k *Kernel) CallAppServer(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if k.cfg.Client == nil {
		return nil, codedErr("unavailable", "app-server 不可用")
	}
	return k.cfg.Client.Call(ctx, method, params, timeout)
}

// RPC calls the app-server. 等价于不带模型选择调用 RPCWithModelSelection。
func (k *Kernel) RPC(ctx context.Context, method string, params json.RawMessage, timeout time.Duration) (json.RawMessage, error) {
	return k.RPCWithModelSelection(ctx, method, params, timeout, nil)
}

// Respond forwards an approval/input response to the app-server and records
// the decision in the audit log.
func (k *Kernel) Respond(store *Store, id, result, errVal json.RawMessage) error {
	if k.cfg.Client == nil {
		return codedErr("unavailable", "app-server 不可用")
	}
	req, err := k.cfg.Client.Respond(id, result, errVal)
	if err != nil {
		return err
	}
	params := map[string]any{}
	_ = json.Unmarshal(req.Params, &params)
	store.Audit("approval", map[string]any{
		"id": json.RawMessage(id), "method": req.Method, "threadId": req.ThreadID,
		"decision": summarizeDecision(result, errVal),
		"command":  params["command"], "cwd": firstNonNil(params["cwd"], params["grantRoot"]),
		"reason": params["reason"],
	})
	return nil
}

// PendingRequests lists app-server requests waiting for a client response.
func (k *Kernel) PendingRequests() []appserver.Request {
	if k.cfg.Client == nil {
		return nil
	}
	return k.cfg.Client.PendingRequests()
}

// EnsureReady starts the app-server on demand and returns its init info.
func (k *Kernel) EnsureReady(ctx context.Context) (map[string]any, error) {
	if k.cfg.Client == nil {
		return nil, codedErr("unavailable", "app-server 不可用")
	}
	return k.cfg.Client.EnsureReady(ctx)
}

// Status reports the app-server connection status.
func (k *Kernel) Status() string {
	if k.cfg.Client == nil {
		return "unavailable"
	}
	return k.cfg.Client.Status()
}

// ThreadStates returns per-thread runtime state tracked by the app-server.
func (k *Kernel) ThreadStates() []appserver.ThreadState {
	if k.cfg.Client == nil {
		return nil
	}
	return k.cfg.Client.ThreadStates()
}

// TrackedThreads is the number of threads the app-server client tracks.
func (k *Kernel) TrackedThreads() int {
	if k.cfg.Client == nil {
		return 0
	}
	return k.cfg.Client.TrackedThreads()
}

// PID is the app-server child process id (0 when not running).
func (k *Kernel) PID() int {
	if k.cfg.Client == nil {
		return 0
	}
	return k.cfg.Client.PID()
}

// Close shuts the app-server down.
func (k *Kernel) Close() {
	if k.cfg.Client != nil {
		k.cfg.Client.Close()
	}
}

// Version is the cdx version reported to clients.
func (k *Kernel) Version() string { return k.cfg.Version }

func firstNonNil(v ...any) any {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}

func summarizeDecision(result, errRaw json.RawMessage) string {
	if len(errRaw) > 0 && string(errRaw) != "null" {
		return "error"
	}
	var obj map[string]any
	if err := json.Unmarshal(result, &obj); err != nil || obj == nil {
		return "empty"
	}
	if v, ok := obj["decision"]; ok && v != nil {
		b, _ := json.Marshal(v)
		return "decision:" + string(b)
	}
	if v, ok := obj["action"]; ok && v != nil {
		return "action:" + str(v)
	}
	if _, ok := obj["answers"]; ok {
		return "answered"
	}
	if _, ok := obj["permissions"]; ok {
		scope := "turn"
		if s := str(obj["scope"]); s != "" {
			scope = s
		}
		return "permissions:" + scope
	}
	return "responded"
}
