function withoutTrailing(path) {
  const value = String(path || '');
  return value.length > 1 ? value.replace(/[\\/]+$/, '') : value;
}

export function relativePathForCopy(path, cwd = '') {
  const value = withoutTrailing(path);
  const root = withoutTrailing(cwd);
  if (!value || !root) return null;
  if (value === root) return '.';

  const prefix = /[\\/]$/.test(root) ? root : root + (root.includes('\\') ? '\\' : '/');
  if (!value.startsWith(prefix)) return null;

  let relative = value.slice(prefix.length);
  const parts = relative.split(/[\\/]/);
  if (!relative || parts.some((part) => !part || part === '..')) return null;
  if (root.includes('\\') && !root.includes('/')) relative = relative.replace(/\\/g, '/');
  return relative;
}
