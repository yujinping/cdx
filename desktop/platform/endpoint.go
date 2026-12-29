package platform

import (
	"fmt"
	"net/url"
	"strings"
)

// Endpoint is the address of a running CDX daemon plus its access token.
type Endpoint struct {
	Base  string // e.g. http://127.0.0.1:4321
	Token string
	Port  int
}

// URL is the page URL with the token in the query string (what the Web UI and
// the browser-based PWA use).
func (e Endpoint) URL() string {
	return fmt.Sprintf("%s/?token=%s", strings.TrimSuffix(e.Base, "/"), url.QueryEscape(strings.TrimSpace(e.Token)))
}

// FromEnv reads an endpoint override from the environment. Tests, E2E harnesses
// and users running against a remote daemon can set CDX_URL (with ?token=…) or
// CDX_BASE plus CDX_TOKEN. It reports false when no override is set.
func FromEnv(getenv func(string) string) (Endpoint, bool) {
	if getenv == nil {
		return Endpoint{}, false
	}
	if raw := strings.TrimSpace(getenv("CDX_URL")); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return Endpoint{}, false
		}
		token := u.Query().Get("token")
		base := u.Scheme + "://" + u.Host
		return Endpoint{Base: base, Token: token, Port: portOf(u)}, true
	}
	base := strings.TrimSpace(getenv("CDX_BASE"))
	if base == "" {
		return Endpoint{}, false
	}
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return Endpoint{}, false
	}
	return Endpoint{Base: u.Scheme + "://" + u.Host, Token: strings.TrimSpace(getenv("CDX_TOKEN")), Port: portOf(u)}, true
}

func portOf(u *url.URL) int {
	p := 0
	if u != nil {
		if v := u.Port(); v != "" {
			_, _ = fmt.Sscanf(v, "%d", &p)
		}
	}
	return p
}
