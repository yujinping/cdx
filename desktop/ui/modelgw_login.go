package ui

import (
	"time"
)

// startModelLogin begins (or rejoins) a cdx-managed model instance login,
// opens the authorization page in the system browser, polls until the login
// finishes and then reloads the model catalog. Nothing about the credentials
// ever reaches the UI.
func (m *Model) startModelLogin(instance string) {
	if m.B == nil || m.S == nil || instance == "" {
		return
	}
	ctx := m.Context()
	go func() {
		res, err := m.S.ModelgwLogin(ctx, instance)
		if err != nil {
			m.post(ctx, func() { m.toast("无法发起登录：" + err.Error()) })
			return
		}
		if res.URL != "" {
			if err := m.openExternalURL(res.URL); err != nil {
				m.post(ctx, func() { m.toast("打开授权页面失败：" + err.Error()) })
			}
		}
		m.post(ctx, func() { m.toast("请在浏览器中完成授权，完成后模型菜单会自动刷新") })
		for i := 0; i < 300; i++ {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			status, err := m.S.ModelgwLoginStatus(ctx, instance)
			if err != nil {
				continue
			}
			switch status.Status {
			case "authorized":
				m.post(ctx, func() {
					_ = m.S.LoadBootstrap(ctx)
					m.toast("已登录，模型菜单已刷新")
				})
				return
			case "failed", "expired", "canceled":
				message := status.Error
				if message == "" {
					message = "登录未完成，请重试"
				}
				m.post(ctx, func() { m.toast(message) })
				return
			}
		}
	}()
}
