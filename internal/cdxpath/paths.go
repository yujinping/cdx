// Package cdxpath owns the on-disk directory layout shared by cdx, cdx-gateway
// and the desktop launcher. User-editable configuration lives under the config
// root; runtime state and credentials live under its states/ child by default.
package cdxpath

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// StateDirName is the default child of the config directory that holds
	// runtime state and model-gateway credentials.
	StateDirName = "states"
	// LegacyStateDirName is the pre-states default state directory.
	LegacyStateDirName = ".codex-web"
)

// Dirs is the resolved cdx directory layout.
type Dirs struct {
	ConfigDir      string
	StateDir       string
	LegacyStateDir string
	ExplicitState  bool
}

// MigrationResult reports what happened to a legacy state tree. Failed means
// no new state was committed and callers must keep using the legacy directory;
// Warnings without Failed may describe legacy files left in place on conflict.
type MigrationResult struct {
	Migrated bool
	Failed   bool
	Warnings []error
}

var legacyConfigFiles = map[string]bool{
	"settings.json":             true,
	"openers.json":              true,
	"workspaces.json":           true,
	"pricing.json":              true,
	"modelgw.toml":              true,
	"model-gateway-config.toml": true,
}

func lookup(lookupEnv func(string) string, key string) string {
	if lookupEnv == nil {
		return ""
	}
	return strings.TrimSpace(lookupEnv(key))
}

// ConfigDir resolves CDX_CONFIG_DIR, then $XDG_CONFIG_HOME/cdx, then
// ~/.config/cdx.
func ConfigDir(lookupEnv func(string) string, home string) string {
	if dir := lookup(lookupEnv, "CDX_CONFIG_DIR"); dir != "" {
		return dir
	}
	if xdg := lookup(lookupEnv, "XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "cdx")
	}
	return filepath.Join(home, ".config", "cdx")
}

// Resolve returns the config directory, the effective state directory and the
// legacy state location. An explicit CDX_STATE_DIR or CODEX_WEB_STATE_DIR wins;
// otherwise state lives under <configDir>/states.
func Resolve(lookupEnv func(string) string, home string) Dirs {
	configDir := ConfigDir(lookupEnv, home)
	legacy := ""
	if home != "" {
		legacy = filepath.Join(home, LegacyStateDirName)
	}
	explicit := lookup(lookupEnv, "CDX_STATE_DIR")
	if explicit == "" {
		explicit = lookup(lookupEnv, "CODEX_WEB_STATE_DIR")
	}
	if explicit != "" {
		return Dirs{ConfigDir: configDir, StateDir: explicit, LegacyStateDir: legacy, ExplicitState: true}
	}
	return Dirs{ConfigDir: configDir, StateDir: filepath.Join(configDir, StateDirName), LegacyStateDir: legacy}
}

// MigrateState moves runtime state from legacy into the new default state
// directory. It is idempotent. When the destination cannot be written it
// leaves the legacy tree usable and reports Failed so the caller can keep using
// it for this process instead of splitting token and credential locations.
func MigrateState(legacy, current string) MigrationResult {
	var result MigrationResult
	if legacy == "" || current == "" || samePath(legacy, current) {
		return result
	}
	info, err := os.Stat(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return result
	}
	if err != nil || !info.IsDir() {
		result.Failed = true
		result.Warnings = append(result.Warnings, errors.New("无法读取旧状态目录"))
		return result
	}

	// Fast path: a normal upgrade has only state under the old directory and
	// no new state directory yet. One rename keeps the move atomic and leaves
	// nothing behind in .codex-web.
	if _, err := os.Stat(current); errors.Is(err, os.ErrNotExist) && !containsLegacyConfig(legacy) {
		if err := os.MkdirAll(filepath.Dir(current), 0o700); err == nil {
			if err := os.Rename(legacy, current); err == nil {
				result.Migrated = true
				result.Warnings = append(result.Warnings, tightenTree(current)...)
				return result
			}
		}
	}

	copy := stateCopy{migratedFiles: make(map[string]bool)}
	if err := copy.copyTree(legacy, current, true); err != nil {
		copy.rollback()
		result.Failed = true
		result.Warnings = append(result.Warnings, fmt.Errorf("无法迁移状态目录: %w", err))
		return result
	}
	result.Migrated = copy.migrated
	result.Warnings = append(result.Warnings, copy.warnings...)
	if copy.migrated {
		copy.removeMigrated(legacy, true)
		result.Warnings = append(result.Warnings, copy.warnings...)
	}
	return result
}

func samePath(a, b string) bool {
	aa, err := filepath.Abs(a)
	if err == nil {
		a = aa
	}
	bb, err := filepath.Abs(b)
	if err == nil {
		b = bb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func containsLegacyConfig(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, entry := range entries {
		if !entry.IsDir() && legacyConfigFiles[entry.Name()] {
			return true
		}
	}
	return false
}

func tightenTree(root string) []error {
	var warnings []error
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			warnings = append(warnings, err)
			return nil
		}
		if entry.IsDir() {
			if err := os.Chmod(path, 0o700); err != nil {
				warnings = append(warnings, err)
			}
			return nil
		}
		if entry.Type().IsRegular() {
			if err := os.Chmod(path, 0o600); err != nil {
				warnings = append(warnings, err)
			}
		}
		return nil
	})
	return warnings
}

type stateCopy struct {
	migrated      bool
	migratedFiles map[string]bool
	createdFiles  []string
	createdDirs   []string
	warnings      []error
}

func (c *stateCopy) copyTree(from, to string, top bool) error {
	if err := c.ensureDir(to); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if top && legacyConfigFiles[entry.Name()] {
			continue
		}
		src := filepath.Join(from, entry.Name())
		dst := filepath.Join(to, entry.Name())
		if entry.IsDir() {
			if info, err := os.Stat(dst); err == nil && !info.IsDir() {
				return fmt.Errorf("%s 不是目录", entry.Name())
			}
			if err := c.copyTree(src, dst, false); err != nil {
				return err
			}
			continue
		}
		if _, err := os.Stat(dst); err == nil {
			continue // destination wins; keep the legacy copy untouched
		}
		if err := copyStateFile(src, dst); err != nil {
			return fmt.Errorf("%s: %w", entry.Name(), err)
		}
		c.createdFiles = append(c.createdFiles, dst)
		c.migratedFiles[src] = true
		c.migrated = true
	}
	return nil
}

func (c *stateCopy) ensureDir(path string) error {
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s 不是目录", filepath.Base(path))
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(path)
	if parent != path {
		if err := c.ensureDir(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	c.createdDirs = append(c.createdDirs, path)
	return nil
}

func copyStateFile(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("不是普通文件")
	}
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	temp, err := os.CreateTemp(filepath.Dir(to), ".cdx-migrate-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := io.Copy(temp, src); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, to)
}

func (c *stateCopy) rollback() {
	for i := len(c.createdFiles) - 1; i >= 0; i-- {
		_ = os.Remove(c.createdFiles[i])
	}
	for i := len(c.createdDirs) - 1; i >= 0; i-- {
		_ = os.Remove(c.createdDirs[i])
	}
}

func (c *stateCopy) removeMigrated(from string, top bool) {
	entries, err := os.ReadDir(from)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if top && legacyConfigFiles[entry.Name()] {
			continue
		}
		path := filepath.Join(from, entry.Name())
		if entry.IsDir() {
			c.removeMigrated(path, false)
			_ = os.Remove(path)
			continue
		}
		if c.migratedFiles[path] {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				c.warnings = append(c.warnings, fmt.Errorf("无法删除已迁移的旧状态文件 %s: %w", entry.Name(), err))
			}
		}
	}
	_ = os.Remove(from)
}
