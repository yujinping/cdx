/*
 * Shared event stream for every Codex Web tab.
 *
 * Browsers allow only six HTTP/1.1 connections per origin. Each tab holding its
 * own EventSource eats one of them, so the seventh tab would sit on
 * "连接中…" forever. A SharedWorker keeps one EventSource for the whole origin
 * and fans the same frames out to every tab; it also replays the last `hello`
 * so a newly opened tab gets the snapshot immediately.
 */

// Resolve the stream relative to this worker so the app also works when it
// is mounted under a path prefix (e.g. /yujinping/codex/).
const EVENTS_URL = new URL('api/events', self.location.href).href;
const RETRY_MIN = 800;
const RETRY_MAX = 15000;

let es = null;
let retryTimer = null;
let backoff = RETRY_MIN;
let helloFrame = '';
const ports = new Set();

function post(port, msg) {
  try { port.postMessage(msg); } catch { /* tab closed */ }
}

function publish(msg) {
  for (const port of ports) post(port, msg);
}

function closeStream() {
  if (!es) return;
  try { es.close(); } catch { /* already closed */ }
  es = null;
}

function scheduleReconnect() {
  if (retryTimer) return;
  retryTimer = setTimeout(() => {
    retryTimer = null;
    openStream();
  }, backoff);
  backoff = Math.min(RETRY_MAX, Math.round(backoff * 1.7));
}

function openStream() {
  if (es) return;
  let src;
  try {
    src = new EventSource(EVENTS_URL);
  } catch {
    scheduleReconnect();
    return;
  }
  es = src;
  src.onopen = () => {
    if (es !== src) return;
    backoff = RETRY_MIN;
    if (retryTimer) { clearTimeout(retryTimer); retryTimer = null; }
    publish({ type: '__conn', ok: true });
  };
  src.onerror = () => {
    if (es !== src) return;
    publish({ type: '__conn', ok: false });
    // EventSource stops permanently on 401/204 or a wrong content type. Always
    // close and create a fresh one instead of trusting the browser's retry.
    closeStream();
    scheduleReconnect();
  };
  src.onmessage = (e) => {
    try {
      if (JSON.parse(e.data).type === 'hello') helloFrame = e.data;
    } catch { /* ignore non-JSON frames */ }
    publish({ type: '__raw', data: e.data });
  };
}

function ensureStream() {
  if (es || retryTimer) return;
  backoff = RETRY_MIN;
  openStream();
}

onconnect = (event) => {
  const port = event.ports[0];
  ports.add(port);
  port.start();
  port.onmessage = (e) => {
    if (e.data?.type !== 'ping') return;
    // Always answer: the page uses this as a liveness probe. Safari can suspend
    // a SharedWorker, and a silent worker must make the page fall back to its
    // own EventSource instead of showing "已连接" forever.
    post(port, { type: 'pong' });
    if (es?.readyState === 1) {
      post(port, { type: '__conn', ok: true });
    } else if (!es || es.readyState === 2) {
      // A closed stream is recreated here; a connecting one is left alone so a
      // fresh page does not flash "正在重连" on every load.
      ensureStream();
    }
  };
  ensureStream();
  if (helloFrame) post(port, { type: '__raw', data: helloFrame });
  if (es?.readyState === 1) post(port, { type: '__conn', ok: true });
};

// Keep the page's watchdog fed during quiet periods. `retry:` comments from the
// server are invisible to EventSource consumers, so send a real app-level ping.
setInterval(() => {
  if (es?.readyState === 1) publish({ type: '__ping' });
}, 15000);
