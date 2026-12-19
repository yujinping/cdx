/* Markdown 渲染结果的 LRU 缓存：切回看过的会话时复用 HTML，不重复跑 renderMarkdown。 */

/** 缓存键：item id + 内容长度 + 状态/阶段。 */
export function markdownCacheKey(id, text, phase = '') {
  return `${id ?? ''}:${String(text ?? '').length}:${phase ?? ''}`;
}

/** 小型 LRU：命中会把条目移到最新；超出上限淘汰最旧。 */
export function createLruCache(limit = 300) {
  const max = Math.max(1, Number(limit) || 1);
  const map = new Map();
  return {
    get(key) {
      if (!map.has(key)) return undefined;
      const value = map.get(key);
      map.delete(key);
      map.set(key, value);
      return value;
    },
    set(key, value) {
      if (map.has(key)) map.delete(key);
      map.set(key, value);
      while (map.size > max) {
        const oldest = map.keys().next().value;
        map.delete(oldest);
      }
      return value;
    },
    has(key) { return map.has(key); },
    delete(key) { return map.delete(key); },
    /** 删除满足谓词的条目，返回删除数量（裁剪历史条目时清缓存用）。 */
    deleteWhere(predicate) {
      let removed = 0;
      for (const [k, v] of [...map.entries()]) {
        if (predicate(k, v)) { map.delete(k); removed++; }
      }
      return removed;
    },
    /** 缓存里所有值字符串的总长度，诊断用。 */
    chars() {
      let n = 0;
      for (const v of map.values()) n += String(v ?? '').length;
      return n;
    },
    clear() { map.clear(); },
    get size() { return map.size; },
    get limit() { return max; },
  };
}
