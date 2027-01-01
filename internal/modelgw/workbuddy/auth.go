package workbuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const refreshSkew = 60 * time.Second

type FileAccountConfig struct {
	Path    string
	Realm   Realm
	BaseURL string
	Client  HTTPClient
}

type FileAccount struct {
	mu          sync.Mutex
	path        string
	realm       Realm
	baseURL     string
	client      HTTPClient
	credentials Credentials
	loaded      bool
}

func NewFileAccount(config FileAccountConfig) (*FileAccount, error) {
	if config.Path == "" {
		return nil, errors.New("WorkBuddy auth path is required")
	}
	if config.Realm == "" {
		config.Realm = RealmCN
	}
	if config.BaseURL == "" {
		config.BaseURL = config.Realm.baseURL()
	}
	if config.Client == nil {
		config.Client = http.DefaultClient
	}
	return &FileAccount{path: config.Path, realm: config.Realm, baseURL: config.BaseURL, client: config.Client}, nil
}

func (a *FileAccount) Current(ctx context.Context) (Credentials, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	credentials, err := a.loadLocked()
	if err != nil {
		return Credentials{}, err
	}
	if !credentials.ExpiresAt.IsZero() && !credentials.ExpiresAt.After(time.Now().Add(refreshSkew)) {
		return a.refreshLocked(ctx, credentials, "", true)
	}
	return credentials, nil
}

func (a *FileAccount) Refresh(ctx context.Context, rejected string) (Credentials, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	credentials, err := a.loadLocked()
	if err != nil {
		return Credentials{}, err
	}
	return a.refreshLocked(ctx, credentials, rejected, false)
}

func (a *FileAccount) loadLocked() (Credentials, error) {
	// Always read the file: the CLI, the web login flow and wb2api can replace
	// it while this process is running.
	contents, err := os.ReadFile(a.path)
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: auth file is unavailable", ErrAuthentication)
	}
	credentials, err := parseCredentials(contents, time.Now())
	if err != nil {
		return Credentials{}, err
	}
	a.credentials = credentials
	return credentials, nil
}

func parseCredentials(contents []byte, now time.Time) (Credentials, error) {
	var root map[string]any
	if err := json.Unmarshal(contents, &root); err != nil {
		return Credentials{}, fmt.Errorf("%w: auth file is not valid JSON", ErrAuthentication)
	}
	auth := root
	if nested, ok := root["auth"].(map[string]any); ok {
		auth = nested
	}
	account, _ := root["account"].(map[string]any)
	access := firstString(auth, "accessToken", "access_token")
	refresh := firstString(auth, "refreshToken", "refresh_token")
	uid := ""
	if account != nil {
		uid = firstString(account, "uid", "userId", "user_id")
	}
	if uid == "" {
		uid = firstString(auth, "uid", "userId", "user_id")
	}
	if access == "" || refresh == "" || uid == "" {
		return Credentials{}, fmt.Errorf("%w: auth file is incomplete", ErrAuthentication)
	}
	enterpriseID := firstString(account, "enterpriseId", "enterprise_id")
	if enterpriseID == "" {
		enterpriseID = firstString(auth, "enterpriseId", "enterprise_id")
	}
	var expiresAt time.Time
	if value := firstNumber(auth, "expiresAt", "expires_at"); value > 0 {
		if value > 1_000_000_000_000 {
			value /= 1000
		}
		expiresAt = time.Unix(value, 0)
	} else if seconds := firstNumber(auth, "expiresIn", "expires_in"); seconds > 0 {
		expiresAt = now.Add(time.Duration(seconds) * time.Second)
	}
	return Credentials{AccessToken: access, RefreshToken: refresh, UID: uid, EnterpriseID: enterpriseID, ExpiresAt: expiresAt}, nil
}

func (a *FileAccount) refreshLocked(ctx context.Context, current Credentials, rejected string, force bool) (Credentials, error) {
	if rejected != "" && current.AccessToken != rejected {
		return current, nil
	}
	if !force && rejected == "" && !current.ExpiresAt.IsZero() && current.ExpiresAt.After(time.Now().Add(refreshSkew)) {
		return current, nil
	}

	body := []byte("{}")
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/v2/plugin/auth/token/refresh", bytes.NewReader(body))
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: refresh request could not be built", ErrAuthentication)
	}
	applyBaseHeaders(request, a.realm)
	request.Header.Set("X-Refresh-Token", current.RefreshToken)
	request.Header.Set("X-Auth-Refresh-Source", "plugin")
	request.Header.Set("X-User-Id", current.UID)
	request.Header.Set("X-Machine-ID", stableID(current.UID, "machine"))
	request.Header.Set("X-Session-ID", stableID(current.UID, "session"))
	if current.EnterpriseID != "" {
		request.Header.Set("X-Enterprise-Id", current.EnterpriseID)
	}
	response, err := a.client.Do(request)
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: refresh request failed", ErrAuthentication)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Credentials{}, fmt.Errorf("%w: refresh token was rejected", ErrAuthentication)
	}
	contents, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return Credentials{}, fmt.Errorf("%w: refresh response could not be read", ErrAuthentication)
	}
	updated, err := parseRefreshResponse(contents, current, time.Now())
	if err != nil {
		return Credentials{}, err
	}
	if err := saveCredentials(a.path, updated); err != nil {
		return Credentials{}, fmt.Errorf("%w: refreshed credentials could not be stored", ErrAuthentication)
	}
	a.credentials = updated
	return updated, nil
}

func parseRefreshResponse(contents []byte, previous Credentials, now time.Time) (Credentials, error) {
	var envelope map[string]any
	if err := json.Unmarshal(contents, &envelope); err != nil {
		return Credentials{}, fmt.Errorf("%w: refresh response is invalid", ErrAuthentication)
	}
	if code := firstNumber(envelope, "code"); code != 0 {
		return Credentials{}, fmt.Errorf("%w: refresh token was rejected", ErrAuthentication)
	}
	data, _ := envelope["data"].(map[string]any)
	if data == nil {
		data = envelope
	}
	access := firstString(data, "accessToken", "access_token")
	if access == "" {
		return Credentials{}, fmt.Errorf("%w: refresh response has no access token", ErrAuthentication)
	}
	refresh := firstString(data, "refreshToken", "refresh_token")
	if refresh == "" {
		refresh = previous.RefreshToken
	}
	updated := previous
	updated.AccessToken = access
	updated.RefreshToken = refresh
	if seconds := firstNumber(data, "expiresIn", "expires_in"); seconds > 0 {
		updated.ExpiresAt = now.Add(time.Duration(seconds) * time.Second)
	}
	return updated, nil
}

func saveCredentials(path string, credentials Credentials) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	payload := map[string]any{
		"accessToken":  credentials.AccessToken,
		"refreshToken": credentials.RefreshToken,
		"uid":          credentials.UID,
	}
	if credentials.EnterpriseID != "" {
		payload["enterpriseId"] = credentials.EnterpriseID
	}
	if !credentials.ExpiresAt.IsZero() {
		payload["expiresAt"] = credentials.ExpiresAt.Unix()
	}
	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	temp, err := os.CreateTemp(filepath.Dir(path), ".auth-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(encoded); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func firstString(object map[string]any, keys ...string) string {
	if object == nil {
		return ""
	}
	for _, key := range keys {
		if value, _ := object[key].(string); value != "" {
			return value
		}
	}
	return ""
}

func firstNumber(object map[string]any, keys ...string) int64 {
	if object == nil {
		return 0
	}
	for _, key := range keys {
		switch value := object[key].(type) {
		case float64:
			return int64(value)
		case int64:
			return value
		case json.Number:
			number, _ := value.Int64()
			return number
		}
	}
	return 0
}
