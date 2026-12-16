package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func openerCompatibleWithFile(opener OpenerInfo, file string) bool {
	ext := strings.ToLower(filepath.Ext(file))
	html := ext == ".html" || ext == ".htm"
	if opener.Kind == "browser" {
		return html
	}
	return true
}

func openerCompatibleWithKind(opener OpenerInfo, kind string) bool {
	return kind == "html" || opener.Kind != "browser"
}

type OpenPreferences struct {
	HTML  string `json:"html,omitempty"`
	Files string `json:"files,omitempty"`
}

func (s *Store) openPreferencesFile() string { return filepath.Join(s.StateDir, "openers.json") }

func (s *Store) LoadOpenPreferences() OpenPreferences {
	var p OpenPreferences
	data, err := os.ReadFile(s.openPreferencesFile())
	if err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

func (s *Store) SaveOpenPreference(kind, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.LoadOpenPreferences()
	switch strings.TrimSpace(kind) {
	case "html":
		p.HTML = id
	case "files":
		p.Files = id
	default:
		return os.ErrInvalid
	}
	s.ensureDir()
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.openPreferencesFile(), data, 0o600)
}
