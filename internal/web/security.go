package web

import (
	"crypto/subtle"
	"net/url"
	"strings"
)

// parseCookies mirrors the forgiving parser used by the Node server: a
// malformed percent-escape in one cookie must not hide the others.
func parseCookies(header string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(header, ";") {
		i := strings.IndexByte(part, '=')
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(part[:i])
		value := strings.TrimSpace(part[i+1:])
		decoded, err := url.QueryUnescape(value)
		if err != nil {
			continue
		}
		out[name] = decoded
	}
	return out
}

func timingSafeEqualStr(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// hostAllowed only accepts loopback Host headers for this exact port. This
// blocks DNS rebinding: evil.test can resolve to 127.0.0.1 but still sends its
// own Host header.
func hostAllowed(host string, port int) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	portStr := itoa(port)
	return h == "127.0.0.1:"+portStr || h == "localhost:"+portStr || h == "[::1]:"+portStr
}

// originAllowed is the same-origin check for state-changing requests. Requests
// without Origin (curl, tests) pass, matching the Node behaviour.
func originAllowed(origin string, port int) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	okHost := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if !okHost {
		return false
	}
	originPort := u.Port()
	if originPort == "" {
		if u.Scheme == "https" {
			originPort = "443"
		} else {
			originPort = "80"
		}
	}
	return originPort == itoa(port)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
