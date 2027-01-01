package workbuddy

import (
	"context"
	"time"
)

type Credentials struct {
	AccessToken  string
	RefreshToken string
	UID          string
	EnterpriseID string
	ExpiresAt    time.Time
}

// Account owns credentials and coordinated refresh. Implementations must return
// the already-refreshed credentials when another caller refreshed the rejected token.
type Account interface {
	Current(context.Context) (Credentials, error)
	Refresh(context.Context, string) (Credentials, error)
}
