// Package kernel is the headless CDX engine: it owns persisted state, the
// event hub, caches, OS integration and the app-server conversation. It has
// no HTTP or UI concepts; the CLI, the Web adapter and the Viva desktop app
// are all thin clients of a running kernel.
package kernel

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/internal/appserver"
	"github.com/yujinping/cdx/internal/modelgw"
)

// Config is everything a kernel needs to run. All fields are filled by the
// host process (cmd/cdx for the daemon, or tests).
type Config struct {
	Version   string
	CWD       string
	StateDir  string
	ConfigDir string
	// LegacyConfig names config files that could not be migrated and are still
	// read from the state directory.
	LegacyConfig     map[string]string
	Client           *appserver.Client
	ModelConfigDir   string
	ManagedProviders modelgw.ManagedProviderSource
}

// Kernel is the in-process CDX engine.
type Kernel struct {
	cfg   Config
	hub   *Hub
	store *Store
	start time.Time

	// rpcCall 调 app-server（cfg.Client 为 nil 时不可用）。
	rpcCall func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error)

	skillsMu sync.Mutex
	skills   map[string]skillsCacheEntry

	usageMu    sync.Mutex
	usageCache map[string]usageCacheEntry

	changesMu    sync.Mutex
	changesCache map[string]threadChangesCache

	terminalLauncher TerminalLauncher

	// md2x 渲染能力探测与产物缓存（见 md2x.go）。
	md2xMu         sync.Mutex
	md2xCache      map[string]md2xCacheEntry
	md2xCacheBytes int64
	md2xCapMu      sync.Mutex
	md2xBinLoaded  bool
	md2xBin        string
	md2xToolsReady bool
	md2xD2         string
	md2xChrome     string
}

func newStoreWithConfig(cfg Config) *Store {
	store := NewStore(cfg.StateDir, cfg.CWD, DetectEditor())
	store.ConfigDir = cfg.ConfigDir
	store.LegacyConfig = cfg.LegacyConfig
	return store
}

// New builds a kernel from cfg.
func New(cfg Config) *Kernel {
	k := &Kernel{
		cfg:              cfg,
		hub:              NewHub(),
		store:            newStoreWithConfig(cfg),
		start:            time.Now(),
		skills:           map[string]skillsCacheEntry{},
		changesCache:     map[string]threadChangesCache{},
		terminalLauncher: launchSystemTerminal,
	}
	if cfg.Client != nil {
		if cfg.ManagedProviders != nil {
			cfg.Client.ExtraEnv = append(cfg.Client.ExtraEnv, cfg.ManagedProviders.Environment()...)
		}
		k.rpcCall = cfg.Client.Call
		cfg.Client.Sink = func(ev any) {
			if m, ok := ev.(map[string]any); ok {
				method, _ := m["method"].(string)
				if method == "skills/changed" {
					k.skillsMu.Lock()
					k.skills = map[string]skillsCacheEntry{}
					k.skillsMu.Unlock()
				}
				if id := EventThreadID(m); id != "" && (strings.HasPrefix(method, "turn/") || strings.HasPrefix(method, "item/")) {
					k.InvalidateThreadChanges(id)
				}
			}
			k.hub.Broadcast(ev)
		}
	}
	return k
}

// SetRPCCall replaces the app-server RPC hook (used by tests).
func (k *Kernel) SetRPCCall(fn func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error)) {
	k.rpcCall = fn
}

// StartedAt is when the kernel was constructed (used by uptime reporting).
func (k *Kernel) StartedAt() time.Time { return k.start }

// Hub returns the process-wide event fan-out hub.
func (k *Kernel) Hub() *Hub { return k.hub }

// Store returns the kernel's persisted-state store (settings, workspaces,
// file index cache, audit log, opener preferences).
func (k *Kernel) Store() *Store { return k.store }

// SetStore replaces the store. It exists as a test seam for hosts that need a
// store with custom roots.
func (k *Kernel) SetStore(s *Store) { k.store = s }

// Client returns the app-server client (nil in tests that do not need one).
func (k *Kernel) Client() *appserver.Client { return k.cfg.Client }
