package app

import (
	"context"
	"testing"

	"github.com/yujinping/cdx/api"
)

// TestModelMenuIncludesUnavailableManagedSource: an unavailable but
// login-capable managed source has no model id and still forms a group so the
// menu can offer its login action.
func TestModelMenuIncludesUnavailableManagedSource(t *testing.T) {
	models := []api.Model{{
		Value: "", Label: "WorkBuddy", Provider: "cdx_modelgw_workbuddy", ProviderLabel: "WorkBuddy",
		Source: "managed:workbuddy", SourceLabel: "WorkBuddy", Disabled: true, DisabledReason: "账号凭据不可用",
		Instance: "workbuddy", LoginSupported: true,
	}}
	groups := buildModelMenu(models, api.ModelSelection{})
	if len(groups) != 1 || len(groups[0].Options) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	opt := groups[0].Options[0]
	if !opt.Model.Disabled || !opt.Model.LoginSupported || opt.Model.Instance != "workbuddy" {
		t.Fatalf("option = %+v", opt)
	}
}

func TestStateModelgwLoginDelegatesToBackend(t *testing.T) {
	s, _ := testState()
	res, err := s.ModelgwLogin(context.Background(), "workbuddy")
	if err != nil || !res.OK || res.Status != "pending" {
		t.Fatalf("ModelgwLogin = %+v, %v", res, err)
	}
	status, err := s.ModelgwLoginStatus(context.Background(), "workbuddy")
	if err != nil || status.Status != "authorized" {
		t.Fatalf("ModelgwLoginStatus = %+v, %v", status, err)
	}
	if err := s.ModelgwLogout(context.Background(), "workbuddy"); err != nil {
		t.Fatalf("ModelgwLogout: %v", err)
	}
}
