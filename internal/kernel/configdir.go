package kernel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// GatewayConfigFileName is the model gateway instance config inside the cdx
// config directory.
const GatewayConfigFileName = "model-gateway-config.toml"

// configFileMigrations lists the user-editable files that used to live in the
// state directory and now belong in the config directory.
var configFileMigrations = []struct{ legacy, current string }{
	{"settings.json", "settings.json"},
	{"openers.json", "openers.json"},
	{"workspaces.json", "workspaces.json"},
	{"pricing.json", "pricing.json"},
	{"modelgw.toml", GatewayConfigFileName},
}

// ResolveConfigDir picks the directory for user-editable cdx config:
// CDX_CONFIG_DIR, then $XDG_CONFIG_HOME/cdx, then ~/.config/cdx.
func ResolveConfigDir(lookupEnv func(string) string, home string) string {
	if dir := strings.TrimSpace(lookupEnv("CDX_CONFIG_DIR")); dir != "" {
		return dir
	}
	if xdg := strings.TrimSpace(lookupEnv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "cdx")
	}
	return filepath.Join(home, ".config", "cdx")
}

// MigrateConfigFiles moves user-editable config left in the state directory
// into the config directory. It is idempotent: a file already present in the
// config directory wins and the legacy copy is left alone. Files that could not
// be moved are returned by their config-directory name so the caller keeps
// reading them from the old place.
func MigrateConfigFiles(stateDir, configDir string) (map[string]string, []error) {
	legacy := map[string]string{}
	var warnings []error
	if strings.TrimSpace(configDir) == "" || filepath.Clean(configDir) == filepath.Clean(stateDir) {
		return legacy, warnings
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		warnings = append(warnings, errors.New("无法创建配置目录，配置继续从状态目录读取"))
		for _, item := range configFileMigrations {
			from := filepath.Join(stateDir, item.legacy)
			if _, err := os.Stat(from); err == nil {
				legacy[item.current] = from
			}
		}
		return legacy, warnings
	}
	_ = os.Chmod(configDir, 0o700)
	for _, item := range configFileMigrations {
		from := filepath.Join(stateDir, item.legacy)
		to := filepath.Join(configDir, item.current)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if _, err := os.Stat(to); err == nil {
			continue
		}
		if err := moveConfigFile(from, to); err != nil {
			warnings = append(warnings, fmt.Errorf("无法迁移 %s，继续从状态目录读取", item.current))
			legacy[item.current] = from
		}
	}
	return legacy, warnings
}

func moveConfigFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		_ = os.Chmod(to, 0o600)
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(to), ".migrate-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, to); err != nil {
		return err
	}
	_ = os.Remove(from)
	return nil
}
