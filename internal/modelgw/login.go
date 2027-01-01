package modelgw

import (
	"context"
	"errors"
	"time"
)

// LoginTimeout bounds one device-code login from start to authorization.
const LoginTimeout = 10 * time.Minute

// ErrLoginUnsupported is returned for instances whose adapter has no account
// login (for example Qoder's service-account key).
var ErrLoginUnsupported = errors.New("login is not supported for this model instance")

// LoginChallenge is one pending device-code login. State is opaque and stays
// inside cdx: it completes the flow and is never sent to clients.
type LoginChallenge struct {
	URL       string
	State     string
	ExpiresAt time.Time
}

// LoginState is the externally visible state of an instance's login.
type LoginState string

const (
	LoginNone       LoginState = "none"
	LoginPending    LoginState = "pending"
	LoginAuthorized LoginState = "authorized"
	LoginFailed     LoginState = "failed"
	LoginExpired    LoginState = "expired"
	LoginCanceled   LoginState = "canceled"
)

// LoginStatus describes an instance's login without exposing credentials.
type LoginStatus struct {
	State     LoginState
	URL       string
	ExpiresAt time.Time
	Error     string
}

// LoginManager is the optional account-login surface of a managed provider
// source (implemented by the process-local host).
type LoginManager interface {
	LoginCapable(InstanceID) bool
	BeginLogin(ctx context.Context, instance InstanceID) (LoginStatus, error)
	LoginStatus(instance InstanceID) LoginStatus
	CancelLogin(instance InstanceID) error
	Logout(ctx context.Context, instance InstanceID) error
}

// LoginAdapter is the optional account-login capability of an adapter.
type LoginAdapter interface {
	StartLogin(context.Context) (LoginChallenge, error)
	// PollLogin reports whether the pending login completed; on success the
	// adapter has stored and cached the credentials.
	PollLogin(context.Context, string) (bool, error)
	Logout(context.Context) error
}
