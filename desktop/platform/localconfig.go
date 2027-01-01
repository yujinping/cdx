package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Default sizes shared with the Web UI so both look alike: the sidebar is 288
// wide (min 240) and the right panel 300 (min 280).
const (
	DefaultSidebarWidth    = 288
	MinSidebarWidth        = 240
	DefaultRightPanelWidth = 300
	MinRightPanelWidth     = 280
)

// WindowState is the remembered main-window frame. Valid is false until the
// window has reported a real frame, so a first launch uses the defaults.
type WindowState struct {
	X     int  `json:"x,omitempty"`
	Y     int  `json:"y,omitempty"`
	W     int  `json:"w,omitempty"`
	H     int  `json:"h,omitempty"`
	Valid bool `json:"valid,omitempty"`
}

// LocalConfig is the desktop app's own preferences. It lives outside the cdx
// state directory and is independent of the Web UI's localStorage.
type LocalConfig struct {
	Theme               string      `json:"theme,omitempty"` // "" follows the system; "light" | "dark"
	Window              WindowState `json:"window"`
	SidebarWidth        float32     `json:"sidebarWidth,omitempty"`
	SidebarCollapsed    bool        `json:"sidebarCollapsed,omitempty"`
	RightPanelWidth     float32     `json:"rightPanelWidth,omitempty"`
	RightPanelOpen      bool        `json:"rightPanelOpen,omitempty"`
	ShowCost            bool        `json:"showCost,omitempty"`
	CacheBreakWarn      bool        `json:"cacheBreakWarn"`
	CollapseProcess     bool        `json:"collapseProcess"`
	Notify              bool        `json:"notify,omitempty"`
	UsageCapsule        string      `json:"usageCapsule,omitempty"`   // "context" | "tok" | "cache"
	SortMode            string      `json:"sortMode,omitempty"`       // "updated" | "title"
	ArchivedFilter      string      `json:"archivedFilter,omitempty"` // "hide" | "only"
	ViewMode            string      `json:"viewMode,omitempty"`       // "tree" | "workspace" | "attention"
	SessionLimitEnabled bool        `json:"sessionLimitEnabled,omitempty"`
	SessionLimitCount   int         `json:"sessionLimitCount,omitempty"`
	// Cwd is the current workspace, like the Web UI's localStorage cwd.
	Cwd        string          `json:"cwd,omitempty"`
	WSExpanded map[string]bool `json:"wsExpanded,omitempty"`

	path string
}

// DefaultLocalConfig returns the defaults used when no config file exists.
func DefaultLocalConfig() *LocalConfig {
	return &LocalConfig{
		SidebarWidth:      DefaultSidebarWidth,
		RightPanelWidth:   DefaultRightPanelWidth,
		UsageCapsule:      "context",
		SortMode:          "updated",
		ArchivedFilter:    "hide",
		ViewMode:          "tree",
		SessionLimitCount: 10,
		CacheBreakWarn:    true,
		CollapseProcess:   true,
	}
}

// LocalConfigPath resolves the config file location. CDX_DESKTOP_CONFIG wins
// (tests, E2E); otherwise it is <user config dir>/cdx-desktop/config.json.
func LocalConfigPath(getenv func(string) string) (string, error) {
	if getenv != nil {
		if p := getenv("CDX_DESKTOP_CONFIG"); p != "" {
			return p, nil
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cdx-desktop", "config.json"), nil
}

// LoadLocalConfig reads path, falling back to defaults when the file is missing
// or unreadable. Unknown fields are ignored so newer configs stay readable.
func LoadLocalConfig(path string) *LocalConfig {
	cfg := DefaultLocalConfig()
	cfg.path = path
	if path == "" {
		return cfg
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return cfg
	}
	cfg.path = path
	cfg.clamp()
	return cfg
}

// Save writes the config atomically (temp file + rename). An empty path is a
// no-op so tests and headless runs never touch the user's real config.
func (c *LocalConfig) Save() error {
	if c == nil || c.path == "" {
		return nil
	}
	c.clamp()
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Path is where this config was loaded from ("" for an in-memory config).
func (c *LocalConfig) Path() string { return c.path }

func (c *LocalConfig) clamp() {
	if c.SidebarWidth < MinSidebarWidth {
		c.SidebarWidth = DefaultSidebarWidth
	}
	if c.RightPanelWidth < MinRightPanelWidth {
		c.RightPanelWidth = DefaultRightPanelWidth
	}
	switch c.UsageCapsule {
	case "context", "tok", "cache":
	default:
		c.UsageCapsule = "context"
	}
	switch c.SortMode {
	case "updated", "title":
	default:
		c.SortMode = "updated"
	}
	switch c.ArchivedFilter {
	case "hide", "only":
	default:
		c.ArchivedFilter = "hide"
	}
	switch c.ViewMode {
	case "tree", "workspace", "attention":
	default:
		c.ViewMode = "tree"
	}
	switch c.SessionLimitCount {
	case 5, 10, 15, 20:
	default:
		c.SessionLimitCount = 10
	}
	switch c.Theme {
	case "", "light", "dark":
	default:
		c.Theme = ""
	}
}
