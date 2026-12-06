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

let es = null;
let helloFrame = '';
const ports = new Set();

function post(port, msg) {
  try { port.postMessage(msg); } catch { /* tab closed */ }
}

function publish(msg) {
  for (const port of ports) post(port, msg);
}

function ensureStream() {
  if (es) return;
  es = new EventSource(EVENTS_URL);
  es.onopen = () => publish({ type: '__conn', ok: true });
  es.onerror = () => publish({ type: '__conn', ok: false });
  es.onmessage = (e) => {
    if (!helloFrame) {
      try { if (JSON.parse(e.data).type === 'hello') helloFrame = e.data; } catch { /* ignore */ }
    }
    publish({ type: '__raw', data: e.data });
  };
}

onconnect = (event) => {
  const port = event.ports[0];
  ports.add(port);
  port.start();
  port.onmessage = (e) => {
    if (e.data?.type === 'ping') {
      post(port, { type: '__conn', ok: es?.readyState === 1 });
    }
  };
  ensureStream();
  if (helloFrame) post(port, { type: '__raw', data: helloFrame });
  // Only report an established stream. While it is still CONNECTING, stay
  // quiet: a premature ok:false made the page flash "正在重连" on every load.
  if (es?.readyState === 1) post(port, { type: '__conn', ok: true });
};