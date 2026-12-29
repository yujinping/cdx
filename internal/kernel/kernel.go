// Package kernel is the headless CDX engine: it owns persisted state, the
// event hub, caches, OS integration and the app-server conversation. It has
// no HTTP or UI concepts; the CLI, the Web adapter and the Viva desktop app
// are all thin clients of a running kernel.
package kernel

import "github.com/yujinping/cdx/internal/appserver"

// Config is everything a kernel needs to run. All fields are filled by the
// host process (cmd/cdx for the daemon, or tests).
type Config struct {
	Version  string
	CWD      string
	StateDir string
	Client   *appserver.Client
}

// Kernel is the in-process CDX engine.
type Kernel struct {
	cfg Config
	hub *Hub
}

// New builds a kernel from cfg.
func New(cfg Config) *Kernel {
	return &Kernel{cfg: cfg, hub: NewHub()}
}

// Hub returns the process-wide event fan-out hub.
func (k *Kernel) Hub() *Hub { return k.hub }

// Client returns the app-server client (nil in tests that do not need one).
func (k *Kernel) Client() *appserver.Client { return k.cfg.Client }
