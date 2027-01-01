// cdx-gateway：把 dsh-auth 的实例端口桥接到本机 cdx（127.0.0.1:5299）。
//
// 它只做两件事：
//  1. 改写 Host/Origin：cdx 的 hostAllowed / originAllowed 只认
//     127.0.0.1:<自己的端口>，而 dsh-auth 转发时用的是实例端口。
//  2. 给每个转发请求注入 X-Auth-Token（值取自本机 cdx 的启动令牌
//     <state>/token），并覆盖客户端自带的同名头。dsh-auth 在反代前已经
//     校验过门户会话，网关又是 loopback-only、只由 ssh -R 隧道暴露，
//     所以这里注入等价于「dsh-auth 认证过的请求，cdx 也认」。
//
// 这样网关不需要知道实例的 URL 前缀，也不依赖浏览器 Cookie：
// 换域名、换 slug、换实例都只改 dsh-auth 的路由，本文件不用动。
// 不再有「多实例共用 codex_web_session、Path=/ 互相覆盖」的问题，
// 也不再需要判断 iOS 的 Sec-Fetch-* 头。
package main

import (
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/internal/cdxpath"
)

func main() {
	listen := os.Getenv("CDX_GW_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:5298"
	}
	stateDirs := gatewayStateDirs()
	tokenFile := filepath.Join(stateDirs[0], "token")

	var stateMu sync.Mutex
	var cachedPort, cachedToken string
	var stateAt time.Time
	currentState := func() (string, string) {
		stateMu.Lock()
		defer stateMu.Unlock()
		if time.Since(stateAt) < 2*time.Second && !stateAt.IsZero() {
			return cachedPort, cachedToken
		}
		cachedPort, cachedToken, _ = readStateSnapshot(stateDirs)
		stateAt = time.Now()
		return cachedPort, cachedToken
	}
	upstreamHost := func() string {
		port := "5299"
		if v, _ := currentState(); v != "" {
			port = v
		}
		return net.JoinHostPort("127.0.0.1", port)
	}

	// cdx 重启会换 token；缓存 2 秒，既能跟上重启，又不用每个请求读盘。
	readToken := func() string {
		_, token := currentState()
		return token
	}

	proxy := newProxy(upstreamHost, readToken)
	h := newHandler(proxy, readToken, tokenFile)

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("cdx-gateway 上游 cdx 端口：%s（token 文件 %s）", upstreamHost(), tokenFile)
	log.Printf("cdx-gateway 监听 %s（state=%s）", listen, strings.Join(stateDirs, " ⇢ "))
	log.Fatal(srv.Serve(ln))
}

// gatewayStateDirs returns the directories that may hold cdx's port and token.
// CDX_GW_STATE_DIR is the explicit gateway override; otherwise the new states
// directory is preferred, with the legacy .codex-web directory as a fallback
// while an old daemon is still running.
func gatewayStateDirs() []string {
	if dir := strings.TrimSpace(os.Getenv("CDX_GW_STATE_DIR")); dir != "" {
		return []string{dir}
	}
	home, _ := os.UserHomeDir()
	dirs := cdxpath.Resolve(os.Getenv, home)
	out := []string{dirs.StateDir}
	if !dirs.ExplicitState && dirs.LegacyStateDir != "" && dirs.LegacyStateDir != dirs.StateDir {
		out = append(out, dirs.LegacyStateDir)
	}
	return out
}

func readStateSnapshot(dirs []string) (port, token, tokenFile string) {
	for _, dir := range dirs {
		portRaw, portErr := os.ReadFile(filepath.Join(dir, "cdx.port"))
		tokenRaw, tokenErr := os.ReadFile(filepath.Join(dir, "token"))
		if portErr != nil || tokenErr != nil {
			continue
		}
		port = strings.TrimSpace(string(portRaw))
		token = strings.TrimSpace(string(tokenRaw))
		if port != "" && token != "" {
			return port, token, filepath.Join(dir, "token")
		}
	}
	fallback := ""
	if len(dirs) > 0 {
		fallback = filepath.Join(dirs[0], "token")
	}
	return "", "", fallback
}

// newHandler 在 token 不可读时直接 502：此时注入空 token 只会让 cdx 返回 401，
// 又在 dsh-auth 侧触发一次无意义的「引导」，不如把故障暴露在网关日志里。
func newHandler(proxy http.Handler, readToken func() string, tokenFile string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if readToken() == "" {
			log.Printf("cdx token 不可读：%s", tokenFile)
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "cdx token 不可用", http.StatusBadGateway)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// newProxy 只做 Host/Origin 改写与 token 注入。upstreamHost / readToken
// 做成函数是为了让端口和 token 的变化无需重建 proxy（cdx 重启会换 token）。
func newProxy(upstreamHost func() string, readToken func() string) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: upstreamHost()})
	proxy.FlushInterval = -1 // SSE 即时刷新
	proxy.Director = func(req *http.Request) {
		up := upstreamHost()
		req.URL.Scheme = "http"
		req.URL.Host = up
		// cdx 的 hostAllowed 只认 127.0.0.1:<它自己的端口>
		req.Host = up
		// dsh-auth 会把 Origin 改写成实例端口；cdx 的 originAllowed 同样按自己的端口校验
		if o := req.Header.Get("Origin"); o != "" {
			if pu, err := url.Parse(o); err == nil {
				pu.Scheme = "http"
				pu.Host = up
				req.Header.Set("Origin", pu.String())
			}
		}
		// 客户端自带的 X-Auth-Token 一律丢弃：只有网关知道本机 cdx 的启动令牌。
		req.Header.Del("X-Auth-Token")
		if tok := readToken(); tok != "" {
			req.Header.Set("X-Auth-Token", tok)
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("上游不可用 %s %s：%v", r.Method, r.URL.Path, err)
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "cdx 上游不可用", http.StatusBadGateway)
	}
	return proxy
}
