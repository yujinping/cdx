package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

// parseModelgwInstancePath splits "<instance>/login", "<instance>/login/cancel"
// and "<instance>/logout".
func parseModelgwInstancePath(rest string) (modelgw.InstanceID, string, bool) {
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || len(parts) > 3 {
		return "", "", false
	}
	id, err := url.PathUnescape(parts[0])
	if err != nil || id == "" {
		return "", "", false
	}
	action := strings.Join(parts[1:], "/")
	switch action {
	case "login", "login/cancel", "logout":
		return modelgw.InstanceID(id), action, true
	}
	return "", "", false
}

// handleModelgwInstance is the account-login surface of cdx-managed model
// instances: start a device-code login, poll its state, cancel it or log out.
// Responses never carry credentials; the auth URL is only returned while the
// login is pending.
func (s *Server) handleModelgwInstance(w http.ResponseWriter, r *http.Request, rest string) {
	manager, ok := s.cfg.ManagedProviders.(modelgw.LoginManager)
	if !ok {
		fail(w, 404, "模型网关登录不可用")
		return
	}
	instance, action, ok := parseModelgwInstancePath(rest)
	if !ok {
		fail(w, 404, "未知的模型网关接口")
		return
	}
	switch {
	case r.Method == http.MethodPost && action == "login":
		status, err := manager.BeginLogin(r.Context(), instance)
		if err != nil {
			writeModelgwLoginError(w, err)
			return
		}
		sendJSON(w, 200, modelgwLoginPayload(status))
	case r.Method == http.MethodGet && action == "login":
		status := manager.LoginStatus(instance)
		sendJSON(w, 200, modelgwLoginPayload(status))
	case r.Method == http.MethodPost && action == "login/cancel":
		if err := manager.CancelLogin(instance); err != nil {
			writeModelgwLoginError(w, err)
			return
		}
		sendJSON(w, 200, modelgwLoginPayload(manager.LoginStatus(instance)))
	case r.Method == http.MethodPost && action == "logout":
		if err := manager.Logout(r.Context(), instance); err != nil {
			writeModelgwLoginError(w, err)
			return
		}
		sendJSON(w, 200, map[string]any{"ok": true})
	default:
		fail(w, 405, "该接口不支持此方法")
	}
}

func modelgwLoginPayload(status modelgw.LoginStatus) map[string]any {
	payload := map[string]any{"ok": true, "status": string(status.State)}
	if status.Error != "" {
		payload["error"] = status.Error
	}
	if status.State == modelgw.LoginPending && status.URL != "" {
		payload["url"] = status.URL
		payload["expiresAt"] = status.ExpiresAt.Unix()
	}
	return payload
}

func writeModelgwLoginError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, modelgw.ErrInstanceNotFound):
		fail(w, 404, "模型网关实例不存在")
	case errors.Is(err, modelgw.ErrLoginUnsupported):
		fail(w, 400, "该模型来源不支持登录")
	case errors.Is(err, modelgw.ErrAuthentication):
		fail(w, 502, "WorkBuddy 拒绝了授权请求")
	case errors.Is(err, modelgw.ErrUpstream):
		fail(w, 502, "WorkBuddy 服务暂时不可用")
	default:
		fail(w, 500, "模型网关登录失败")
	}
}
