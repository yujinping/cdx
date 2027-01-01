package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/yujinping/cdx/internal/modelgw"
)

// LoginStart describes one WorkBuddy device-code login.
type LoginStart struct {
	AuthURL   string
	State     string
	ExpiresAt time.Time
}

// StartLogin asks WorkBuddy for a device-code login: the URL the user opens.
func (a *FileAccount) StartLogin(ctx context.Context) (LoginStart, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost,
		a.baseURL+"/v2/plugin/auth/state?platform=CLI", bytes.NewReader([]byte("{}")))
	if err != nil {
		return LoginStart{}, fmt.Errorf("%w: login request could not be built", modelgw.ErrUpstream)
	}
	applyBaseHeaders(request, a.realm)
	request.Header.Set("Content-Type", "application/json")
	response, err := a.client.Do(request)
	if err != nil {
		return LoginStart{}, fmt.Errorf("%w: login request failed", modelgw.ErrUpstream)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return LoginStart{}, fmt.Errorf("%w: login request was rejected", modelgw.ErrUpstream)
	}
	body, err := readLimited(response.Body, 1<<20)
	if err != nil {
		return LoginStart{}, fmt.Errorf("%w: login response could not be read", modelgw.ErrUpstream)
	}
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return LoginStart{}, fmt.Errorf("%w: login response is invalid", modelgw.ErrUpstream)
	}
	data, _ := envelope["data"].(map[string]any)
	if data == nil {
		data = envelope
	}
	state := firstString(data, "state")
	authURL := firstString(data, "authUrl", "auth_url")
	if state == "" || authURL == "" {
		return LoginStart{}, fmt.Errorf("%w: login response is incomplete", modelgw.ErrUpstream)
	}
	return LoginStart{AuthURL: authURL, State: state, ExpiresAt: time.Now().Add(modelgw.LoginTimeout)}, nil
}

// PollLogin checks whether the user completed the device-code login. On success
// the credentials are saved to the instance's credential file and cached.
func (a *FileAccount) PollLogin(ctx context.Context, state string) (bool, error) {
	query := url.Values{}
	query.Set("state", state)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		a.baseURL+"/v2/plugin/auth/token?"+query.Encode(), nil)
	if err != nil {
		return false, fmt.Errorf("%w: login poll request could not be built", modelgw.ErrUpstream)
	}
	applyBaseHeaders(request, a.realm)
	response, err := a.client.Do(request)
	if err != nil {
		return false, fmt.Errorf("%w: login poll request failed", modelgw.ErrUpstream)
	}
	body, readErr := readLimited(response.Body, 1<<20)
	response.Body.Close()
	if readErr != nil {
		return false, fmt.Errorf("%w: login poll response could not be read", modelgw.ErrUpstream)
	}
	if response.StatusCode == http.StatusUnauthorized {
		return false, fmt.Errorf("%w: login poll was rejected", modelgw.ErrAuthentication)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false, fmt.Errorf("%w: login poll failed", modelgw.ErrUpstream)
	}
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return false, fmt.Errorf("%w: login poll response is invalid", modelgw.ErrUpstream)
	}
	if code := firstNumber(envelope, "code"); code != 0 {
		return false, nil // the user has not finished yet
	}
	data, _ := envelope["data"].(map[string]any)
	access := firstString(data, "accessToken", "access_token")
	refresh := firstString(data, "refreshToken", "refresh_token")
	if access == "" || refresh == "" {
		return false, nil
	}
	now := time.Now()
	credentials := Credentials{AccessToken: access, RefreshToken: refresh}
	if seconds := firstNumber(data, "expiresIn", "expires_in"); seconds > 0 {
		credentials.ExpiresAt = now.Add(time.Duration(seconds) * time.Second)
	}
	account, err := a.fetchLoginAccount(ctx, state, access)
	if err != nil {
		return false, err
	}
	credentials.UID = account.uid
	credentials.EnterpriseID = account.enterpriseID
	if err := saveCredentials(a.path, credentials); err != nil {
		return false, fmt.Errorf("%w: credentials could not be stored", modelgw.ErrAuthentication)
	}
	a.mu.Lock()
	a.credentials = credentials
	a.loaded = true
	a.mu.Unlock()
	return true, nil
}

type loginAccount struct {
	uid          string
	enterpriseID string
}

func (a *FileAccount) fetchLoginAccount(ctx context.Context, state, access string) (loginAccount, error) {
	query := url.Values{}
	query.Set("state", state)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		a.baseURL+"/v2/plugin/login/account?"+query.Encode(), nil)
	if err != nil {
		return loginAccount{}, fmt.Errorf("%w: account request could not be built", modelgw.ErrUpstream)
	}
	applyBaseHeaders(request, a.realm)
	request.Header.Set("Authorization", "Bearer "+access)
	response, err := a.client.Do(request)
	if err != nil {
		return loginAccount{}, fmt.Errorf("%w: account request failed", modelgw.ErrUpstream)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return loginAccount{}, fmt.Errorf("%w: account request was rejected", modelgw.ErrUpstream)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return loginAccount{}, fmt.Errorf("%w: account response could not be read", modelgw.ErrUpstream)
	}
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return loginAccount{}, fmt.Errorf("%w: account response is invalid", modelgw.ErrUpstream)
	}
	data, _ := envelope["data"].(map[string]any)
	if data == nil {
		data = envelope
	}
	uid := firstString(data, "uid", "userId", "user_id")
	if uid == "" {
		return loginAccount{}, fmt.Errorf("%w: account response did not include a uid", modelgw.ErrUpstream)
	}
	return loginAccount{uid: uid, enterpriseID: firstString(data, "enterpriseId", "enterprise_id")}, nil
}

// Logout removes the stored credentials and forgets the cached ones.
func (a *FileAccount) Logout() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.Remove(a.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.credentials = Credentials{}
	a.loaded = false
	return nil
}

// StartLogin exposes the account's device-code login as an adapter capability.
func (a *Adapter) StartLogin(ctx context.Context) (modelgw.LoginChallenge, error) {
	account, ok := a.account.(interface {
		StartLogin(context.Context) (LoginStart, error)
	})
	if !ok {
		return modelgw.LoginChallenge{}, modelgw.ErrLoginUnsupported
	}
	start, err := account.StartLogin(ctx)
	if err != nil {
		return modelgw.LoginChallenge{}, err
	}
	return modelgw.LoginChallenge{URL: start.AuthURL, State: start.State, ExpiresAt: start.ExpiresAt}, nil
}

// PollLogin reports whether the pending device-code login completed.
func (a *Adapter) PollLogin(ctx context.Context, state string) (bool, error) {
	account, ok := a.account.(interface {
		PollLogin(context.Context, string) (bool, error)
	})
	if !ok {
		return false, modelgw.ErrLoginUnsupported
	}
	return account.PollLogin(ctx, state)
}

// Logout removes the account's stored credentials.
func (a *Adapter) Logout(ctx context.Context) error {
	account, ok := a.account.(interface{ Logout() error })
	if !ok {
		return modelgw.ErrLoginUnsupported
	}
	return account.Logout()
}
