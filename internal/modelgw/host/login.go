package host

import (
	"context"
	"errors"
	"sync"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
)

// loginPollInterval is how often a pending device-code login is polled.
var loginPollInterval = 2 * time.Second

type loginSession struct {
	mu        sync.Mutex
	state     mg.LoginState
	url       string
	expiresAt time.Time
	errText   string
	canceled  bool
	cancel    context.CancelFunc
	done      chan struct{}
}

func (s *loginSession) status() mg.LoginStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := mg.LoginStatus{State: s.state, Error: s.errText}
	if s.state == mg.LoginPending {
		status.URL = s.url
		status.ExpiresAt = s.expiresAt
	}
	return status
}

// LoginCapable reports whether the instance's adapter supports account login.
func (h *Host) LoginCapable(instance mg.InstanceID) bool {
	adapter, ok := h.registry.Adapter(instance)
	if !ok {
		return false
	}
	_, ok = adapter.(mg.LoginAdapter)
	return ok
}

// BeginLogin starts (or returns the running) device-code login for instance.
func (h *Host) BeginLogin(ctx context.Context, instance mg.InstanceID) (mg.LoginStatus, error) {
	adapter, ok := h.registry.Adapter(instance)
	if !ok {
		return mg.LoginStatus{}, mg.ErrInstanceNotFound
	}
	login, ok := adapter.(mg.LoginAdapter)
	if !ok {
		return mg.LoginStatus{}, mg.ErrLoginUnsupported
	}
	h.loginMu.Lock()
	defer h.loginMu.Unlock()
	if session := h.logins[instance]; session != nil {
		if status := session.status(); status.State == mg.LoginPending && time.Now().Before(status.ExpiresAt) {
			return status, nil
		}
	}
	challenge, err := login.StartLogin(ctx)
	if err != nil {
		return mg.LoginStatus{}, err
	}
	expiresAt := challenge.ExpiresAt
	if expiresAt.IsZero() || expiresAt.After(time.Now().Add(mg.LoginTimeout)) {
		expiresAt = time.Now().Add(mg.LoginTimeout)
	}
	runCtx, cancel := context.WithDeadline(context.Background(), expiresAt)
	session := &loginSession{
		state: mg.LoginPending, url: challenge.URL, expiresAt: expiresAt,
		cancel: cancel, done: make(chan struct{}),
	}
	if old := h.logins[instance]; old != nil && old.cancel != nil {
		old.cancel()
	}
	h.logins[instance] = session
	go h.pollLogin(runCtx, login, session, challenge.State)
	return session.status(), nil
}

func (h *Host) pollLogin(ctx context.Context, adapter mg.LoginAdapter, session *loginSession, state string) {
	defer close(session.done)
	ticker := time.NewTicker(loginPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			h.finishLogin(session, mg.LoginExpired, "登录超时，请重新发起")
			return
		case <-ticker.C:
		}
		done, err := adapter.PollLogin(ctx, state)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			h.finishLogin(session, mg.LoginFailed, loginFailureText(err))
			return
		}
		if done {
			h.finishLogin(session, mg.LoginAuthorized, "")
			return
		}
	}
}

func (h *Host) finishLogin(session *loginSession, state mg.LoginState, errText string) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.state != mg.LoginPending {
		return
	}
	if session.canceled {
		session.state = mg.LoginCanceled
		session.errText = ""
	} else {
		session.state = state
		session.errText = errText
	}
	session.url = ""
}

func loginFailureText(err error) string {
	switch {
	case errors.Is(err, mg.ErrAuthentication):
		return "WorkBuddy 拒绝了授权请求"
	case errors.Is(err, mg.ErrUpstream):
		return "WorkBuddy 服务暂时不可用"
	default:
		return "登录失败"
	}
}

// LoginStatus returns the instance's last login state without credentials.
func (h *Host) LoginStatus(instance mg.InstanceID) mg.LoginStatus {
	h.loginMu.Lock()
	session := h.logins[instance]
	h.loginMu.Unlock()
	if session == nil {
		return mg.LoginStatus{State: mg.LoginNone}
	}
	return session.status()
}

// CancelLogin stops a pending login; a completed or missing login is a no-op.
func (h *Host) CancelLogin(instance mg.InstanceID) error {
	h.loginMu.Lock()
	session := h.logins[instance]
	h.loginMu.Unlock()
	if session == nil {
		return nil
	}
	session.mu.Lock()
	if session.state == mg.LoginPending {
		session.canceled = true
	}
	session.mu.Unlock()
	if session.cancel != nil {
		session.cancel()
	}
	select {
	case <-session.done:
	case <-time.After(time.Second):
	}
	if session.status().State == mg.LoginPending {
		session.mu.Lock()
		session.state = mg.LoginCanceled
		session.url = ""
		session.mu.Unlock()
	}
	return nil
}

// Logout deletes the instance's credentials and forgets the login state.
func (h *Host) Logout(ctx context.Context, instance mg.InstanceID) error {
	adapter, ok := h.registry.Adapter(instance)
	if !ok {
		return mg.ErrInstanceNotFound
	}
	login, ok := adapter.(mg.LoginAdapter)
	if !ok {
		return mg.ErrLoginUnsupported
	}
	_ = h.CancelLogin(instance)
	if err := login.Logout(ctx); err != nil {
		return err
	}
	h.loginMu.Lock()
	delete(h.logins, instance)
	h.loginMu.Unlock()
	return nil
}
