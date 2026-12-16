function extension(path) {
  const base = String(path || '').replace(/\\/g, '/').split('/').pop() || '';
  const dot = base.lastIndexOf('.');
  return dot > 0 ? base.slice(dot + 1).toLowerCase() : '';
}

export function openerKind(path) {
  const ext = extension(path);
  return ext === 'html' || ext === 'htm' ? 'html' : 'files';
}

const FALLBACK_BROWSER = { id: 'browser-default', label: '默认浏览器', kind: 'browser', defaultBrowser: true };
const FALLBACK_GENERAL = { id: 'default', label: '系统默认应用', kind: 'general' };

export function isBrowserOpener(id) {
  return id === 'browser-default' || String(id || '').startsWith('browser-');
}

export function compatibleOpeners(list, path) {
  const source = Array.isArray(list) ? list.filter((o) => o && o.id && o.available !== false) : [];
  const kind = openerKind(path);
  if (kind !== 'html') {
    const general = source.filter((o) => o.kind !== 'browser');
    return general.length ? general : [FALLBACK_GENERAL];
  }
  const browsers = source.filter((o) => o.kind === 'browser');
  const general = source.filter((o) => o.kind !== 'browser');
  browsers.sort((a, b) => Number(Boolean(b.defaultBrowser)) - Number(Boolean(a.defaultBrowser)));
  const candidates = [...browsers, ...general];
  return candidates.length ? candidates : [FALLBACK_BROWSER, FALLBACK_GENERAL];
}

export function currentOpener(path, list, preferences, preferred = '') {
  const candidates = compatibleOpeners(list, path);
  const kind = openerKind(path);
  const saved = preferences && preferences[kind];
  if (saved && candidates.some((o) => o.id === saved)) return saved;
  const browser = candidates.find((o) => o.kind === 'browser' && o.defaultBrowser)
    || candidates.find((o) => o.kind === 'browser');
  if (kind === 'html' && browser) return browser.id;
  if (preferred && candidates.some((o) => o.id === preferred)) return preferred;
  return candidates[0]?.id || 'default';
}
