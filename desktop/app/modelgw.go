package app

import (
	"context"

	"github.com/yujinping/cdx/api"
)

// ModelgwLogin starts (or reports) a device-code login for a cdx-managed model
// instance. The response carries the authorization URL only while pending.
func (s *State) ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return s.Backend.ModelgwLogin(ctx, instance)
}

// ModelgwLoginStatus reads the pending login's state.
func (s *State) ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return s.Backend.ModelgwLoginStatus(ctx, instance)
}

// ModelgwLogout deletes the instance's stored credentials.
func (s *State) ModelgwLogout(ctx context.Context, instance string) error {
	return s.Backend.ModelgwLogout(ctx, instance)
}
