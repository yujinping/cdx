package kernel

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

type skillsCacheEntry struct {
	at     time.Time
	skills []map[string]any
}

// SkillsResult is the per-workspace skill list (cached for one minute).
type SkillsResult struct {
	Cached bool
	CWD    string
	Skills []map[string]any
	Errors []any
}

// Skills lists app-server skills for cwd, caching the result for a minute;
// app-server's skills/changed notification clears the cache (see New).
func (k *Kernel) Skills(ctx context.Context, store *Store, cwd string) (SkillsResult, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		cwd = store.DefaultCWD
	}
	cwd = NormalizePath(cwd, store.Home)
	if !IsDir(cwd) {
		cwd = store.DefaultCWD
	}
	k.skillsMu.Lock()
	hit, ok := k.skills[cwd]
	k.skillsMu.Unlock()
	if ok && time.Since(hit.at) < time.Minute {
		return SkillsResult{Cached: true, CWD: cwd, Skills: hit.skills}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, err := k.cfg.Client.Call(ctx, "skills/list", map[string]any{"cwds": []string{cwd}}, 20*time.Second)
	if err != nil {
		return SkillsResult{}, err
	}
	var parsed struct {
		Data []struct {
			Cwd    string `json:"cwd"`
			Skills []struct {
				Name             string `json:"name"`
				Description      string `json:"description"`
				ShortDescription string `json:"shortDescription"`
				Path             string `json:"path"`
				Scope            string `json:"scope"`
				Enabled          *bool  `json:"enabled"`
			} `json:"skills"`
			Errors []any `json:"errors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return SkillsResult{}, err
	}
	seen := map[string]bool{}
	out := make([]map[string]any, 0, 64)
	var errs []any
	for _, entry := range parsed.Data {
		errs = append(errs, entry.Errors...)
		for _, sk := range entry.Skills {
			if sk.Name == "" || seen[sk.Name] || (sk.Enabled != nil && !*sk.Enabled) {
				continue
			}
			seen[sk.Name] = true
			out = append(out, map[string]any{
				"name":             sk.Name,
				"description":      sk.Description,
				"shortDescription": sk.ShortDescription,
				"path":             sk.Path,
				"scope":            sk.Scope,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return str(out[i]["name"]) < str(out[j]["name"]) })
	k.skillsMu.Lock()
	k.skills[cwd] = skillsCacheEntry{at: time.Now(), skills: out}
	k.skillsMu.Unlock()
	return SkillsResult{CWD: cwd, Skills: out, Errors: errs}, nil
}
