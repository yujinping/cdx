package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
	"github.com/yujinping/cdx/internal/modelgw/httpapi"
)

const GatewayTokenEnvironment = "CDX_MODEL_GATEWAY_TOKEN"

// InstanceConfig is non-secret provider metadata. Credentials belong to the adapter
// and are referenced only by the opaque CredentialRef inside the process.
type InstanceConfig struct {
	ID            mg.InstanceID
	DisplayName   string
	AdapterName   string
	CredentialRef string
}

// Host owns the loopback Responses gateway used by one Codex app-server process.
type Host struct {
	registry *mg.Registry
	gateway  *mg.Gateway

	mu        sync.RWMutex
	instances map[mg.InstanceID]InstanceConfig

	loginMu sync.Mutex
	logins  map[mg.InstanceID]*loginSession

	startMu   sync.Mutex
	listener  net.Listener
	server    *http.Server
	cancel    context.CancelFunc
	token     string
	baseURL   string
	closeOnce sync.Once
	closeErr  error
}

func NewHost() *Host {
	registry := mg.NewRegistry()
	return &Host{
		registry: registry, gateway: mg.NewGateway(registry), instances: make(map[mg.InstanceID]InstanceConfig),
		logins: make(map[mg.InstanceID]*loginSession),
	}
}

func (h *Host) Register(config InstanceConfig, adapter mg.Adapter) error {
	if strings.TrimSpace(string(config.ID)) == "" {
		return errors.New("model provider instance ID is required")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.instances[config.ID]; exists {
		return mg.ErrInstanceExists
	}
	if err := h.registry.Register(config.ID, adapter); err != nil {
		return err
	}
	h.instances[config.ID] = config
	return nil
}

func (h *Host) Start() error {
	h.startMu.Lock()
	defer h.startMu.Unlock()
	if h.listener != nil {
		return nil
	}
	token, err := randomGatewayToken()
	if err != nil {
		return errors.New("could not generate local model gateway credential")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("could not bind local model gateway")
	}
	ctx, cancel := context.WithCancel(context.Background())
	server := &http.Server{
		Handler:           httpapi.New(h.gateway, token, httpapi.Limits{}),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	h.listener = listener
	h.server = server
	h.cancel = cancel
	h.token = token
	h.baseURL = "http://" + listener.Addr().String()
	go func() { _ = server.Serve(listener) }()
	return nil
}

func (h *Host) Close() error {
	h.closeOnce.Do(func() {
		h.startMu.Lock()
		server := h.server
		cancel := h.cancel
		h.startMu.Unlock()
		if cancel != nil {
			cancel()
		}
		if server != nil {
			h.closeErr = server.Close()
		}
	})
	return h.closeErr
}

func (h *Host) BaseURL() string {
	h.startMu.Lock()
	defer h.startMu.Unlock()
	return h.baseURL
}

// Token is the process-local credential passed only through the Codex child
// environment. It must never be included in a UI/API response.
func (h *Host) Token() string {
	h.startMu.Lock()
	defer h.startMu.Unlock()
	return h.token
}

func (h *Host) Environment() []string {
	if token := h.Token(); token != "" {
		return []string{GatewayTokenEnvironment + "=" + token}
	}
	return nil
}

func (h *Host) Instances() []mg.InstanceInfo {
	h.mu.RLock()
	out := make([]mg.InstanceInfo, 0, len(h.instances))
	for _, config := range h.instances {
		name := strings.TrimSpace(config.DisplayName)
		if name == "" {
			name = config.AdapterName
		}
		out = append(out, mg.InstanceInfo{ID: config.ID, DisplayName: name, AdapterName: config.AdapterName})
	}
	h.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *Host) Catalog(ctx context.Context) mg.Catalog {
	return h.gateway.ListModels(ctx)
}

func (h *Host) Target(instance mg.InstanceID) (mg.ProviderTarget, error) {
	h.mu.RLock()
	_, ok := h.instances[instance]
	h.mu.RUnlock()
	if !ok {
		return mg.ProviderTarget{}, mg.ErrInstanceNotFound
	}
	base := h.BaseURL()
	if base == "" {
		return mg.ProviderTarget{}, errors.New("local model gateway is not running")
	}
	return mg.ProviderTarget{
		ProviderID: "cdx_modelgw_" + instanceHash(instance),
		BaseURL:    base + "/providers/" + escapeInstance(instance) + "/v1",
		EnvKey:     GatewayTokenEnvironment,
	}, nil
}

func instanceHash(instance mg.InstanceID) string {
	sum := sha256.Sum256([]byte(instance))
	return hex.EncodeToString(sum[:16])
}

func escapeInstance(instance mg.InstanceID) string {
	// Instance IDs are opaque. Path escaping keeps slashes and reserved characters
	// from becoming route separators without changing the routing identity.
	return strings.ReplaceAll(strings.ReplaceAll(string(instance), "%", "%25"), "/", "%2F")
}

func randomGatewayToken() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer), nil
}
