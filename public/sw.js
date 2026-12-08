/*
 * 最小 pass-through Service Worker。
 *
 * Chrome 桌面版 112+ 允许没有 SW 的页面从菜单「安装为应用」，但地址栏里的
 * 安装图标和 beforeinstallprompt 仍要求页面注册一个带 fetch 处理的 SW。
 * 这里只做转发、不做任何缓存：cdx 是本地服务，静态资源本来就每次现取，
 * 缓存反而会让升级后仍跑到旧代码。
 */
const SCOPE = new URL('./', self.location.href);
const API_PREFIX = new URL('api/', SCOPE).pathname;

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  // 令牌换 Cookie 的跳转交给浏览器原生处理，避免 SW 介入 Set-Cookie。
  if (url.searchParams.has('token')) return;
  // SSE 与其他 API 不经过 SW，避免长连接受 worker 生命周期影响。
  if (url.pathname.startsWith(API_PREFIX)) return;
  event.respondWith(fetch(req));
});
