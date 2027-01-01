package cdxclient

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/yujinping/cdx/desktop/app"
)

const (
	remoteImageTimeout       = 15 * time.Second
	remoteImageRedirectLimit = 5
	maxRemoteImageBytes      = 20 << 20
)

var defaultRemoteImages = newRemoteImageFetcher()

// RemoteImage downloads a public Markdown image without changing the daemon
// HTTP client's connection, proxy or cookie semantics.
func (c *Client) RemoteImage(ctx context.Context, rawURL string) (app.RemoteImage, error) {
	return defaultRemoteImages.fetch(ctx, rawURL)
}

type remoteImageFetcher struct {
	client   *http.Client
	resolver func(context.Context, string) ([]net.IPAddr, error)
	dialer   *net.Dialer
	blocked  func(net.IP) bool
	maxBytes int64
}

func newRemoteImageFetcher() *remoteImageFetcher {
	f := &remoteImageFetcher{
		resolver: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return net.DefaultResolver.LookupIPAddr(ctx, host)
		},
		dialer:   &net.Dialer{Timeout: 5 * time.Second},
		blocked:  blockedRemoteImageIP,
		maxBytes: maxRemoteImageBytes,
	}
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            f.dialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		IdleConnTimeout:        30 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
	f.client = &http.Client{
		Transport:     transport,
		Timeout:       remoteImageTimeout,
		CheckRedirect: f.checkRedirect,
	}
	return f
}

func (f *remoteImageFetcher) fetch(ctx context.Context, rawURL string) (app.RemoteImage, error) {
	cleanURL, err := validateRemoteImageURL(rawURL)
	if err != nil {
		return app.RemoteImage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cleanURL, nil)
	if err != nil {
		return app.RemoteImage{}, fmt.Errorf("remote image: %w", err)
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp,image/bmp,image/svg+xml")

	resp, err := f.client.Do(req)
	if err != nil {
		return app.RemoteImage{}, fmt.Errorf("remote image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return app.RemoteImage{}, fmt.Errorf("remote image: HTTP %s", resp.Status)
	}
	ext, err := remoteImageExtension(resp.Header.Get("Content-Type"))
	if err != nil {
		return app.RemoteImage{}, err
	}
	limit := f.maxBytes
	if limit <= 0 {
		limit = maxRemoteImageBytes
	}
	if resp.ContentLength > limit {
		return app.RemoteImage{}, fmt.Errorf("remote image: response exceeds %d bytes", limit)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return app.RemoteImage{}, fmt.Errorf("remote image: read body: %w", err)
	}
	if int64(len(data)) > limit {
		return app.RemoteImage{}, fmt.Errorf("remote image: response exceeds %d bytes", limit)
	}
	return app.RemoteImage{Data: data, Ext: ext}, nil
}

func (f *remoteImageFetcher) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > remoteImageRedirectLimit {
		return fmt.Errorf("remote image: more than %d redirects", remoteImageRedirectLimit)
	}
	_, err := validateRemoteImageURL(req.URL.String())
	return err
}

func (f *remoteImageFetcher) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("remote image: invalid dial address %q: %w", address, err)
	}
	if blockedRemoteImageHostname(host) {
		return nil, fmt.Errorf("remote image: host %q is blocked", host)
	}
	ips := make([]net.IP, 0, 4)
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		resolved, err := f.resolver(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("remote image: resolve %q: %w", host, err)
		}
		for _, entry := range resolved {
			ips = append(ips, entry.IP)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("remote image: host %q has no addresses", host)
	}
	for _, ip := range ips {
		if f.blocked(ip) {
			return nil, fmt.Errorf("remote image: host %q resolves to blocked address %s", host, ip)
		}
	}
	var lastErr error
	for _, ip := range ips {
		conn, err := f.dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("remote image: connect %q: %w", host, lastErr)
}

func validateRemoteImageURL(raw string) (string, error) {
	if raw == "" || raw != strings.TrimSpace(raw) || containsRemoteImageControl(raw) {
		return "", fmt.Errorf("remote image: invalid URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.Opaque != "" {
		return "", fmt.Errorf("remote image: invalid URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("remote image: unsupported URL scheme %q", parsed.Scheme)
	}
	if blockedRemoteImageHostname(parsed.Hostname()) {
		return "", fmt.Errorf("remote image: host %q is blocked", parsed.Hostname())
	}
	parsed.Scheme = scheme
	parsed.Fragment = ""
	return parsed.String(), nil
}

func blockedRemoteImageHostname(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func containsRemoteImageControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func remoteImageExtension(contentType string) (string, error) {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType == "" {
		return "", fmt.Errorf("remote image: invalid Content-Type %q", contentType)
	}
	switch strings.ToLower(mediaType) {
	case "image/png":
		return ".png", nil
	case "image/jpeg", "image/jpg":
		return ".jpeg", nil
	case "image/gif":
		return ".gif", nil
	case "image/webp":
		return ".webp", nil
	case "image/bmp", "image/x-bmp", "image/x-ms-bmp":
		return ".bmp", nil
	case "image/svg+xml":
		return ".svg", nil
	default:
		return "", fmt.Errorf("remote image: unsupported Content-Type %q", mediaType)
	}
}

var blockedRemoteImagePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func blockedRemoteImageIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	for _, prefix := range blockedRemoteImagePrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
