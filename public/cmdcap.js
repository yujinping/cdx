// 命令输出在浏览器里的内存硬上限：超过 TRIM_AT 才压回 LIMIT，
// 保留头部 + 尾部，中间插入固定省略标记。导出仍走服务端全量。

export const COMMAND_OUTPUT_LIMIT = 1 << 20;
export const COMMAND_OUTPUT_HEAD = 64 << 10;
export const COMMAND_OUTPUT_TRIM_AT = Math.floor(COMMAND_OUTPUT_LIMIT * 1.5);

const MARKER_RE = /\n… 已省略 (\d+) 个字符 …\n/;
const markerFor = (n) => `\n… 已省略 ${n} 个字符 …\n`;

const isHighSurrogate = (c) => c >= 0xd800 && c <= 0xdbff;
const isLowSurrogate = (c) => c >= 0xdc00 && c <= 0xdfff;

export function trimCommandOutput(text, opts = {}) {
  const limit = opts.limit ?? COMMAND_OUTPUT_LIMIT;
  const head = opts.head ?? COMMAND_OUTPUT_HEAD;
  const base = text == null ? '' : String(text);
  let omitted = opts.omitted || 0;
  if (base.length <= limit) return { text: base, omitted };

  // 上一次裁剪留下的标记不算「被省略的真实字符」，避免累计数虚高。
  let priorStart = -1;
  let priorEnd = -1;
  const prior = base.match(MARKER_RE);
  if (prior) {
    priorStart = prior.index;
    priorEnd = prior.index + prior[0].length;
  }

  // 头部保留窗口：切点优先落在换行处（不小于一半窗口时），且不拆代理对。
  let headEnd = Math.min(Math.max(head, 0), limit);
  const nlHead = base.lastIndexOf('\n', headEnd - 1);
  if (nlHead >= 0 && nlHead + 1 >= headEnd / 2) headEnd = nlHead + 1;
  if (headEnd > 0 && headEnd < base.length
    && isHighSurrogate(base.charCodeAt(headEnd - 1)) && isLowSurrogate(base.charCodeAt(headEnd))) {
    headEnd -= 1;
  }

  // 尾部起点需要迭代收敛：省略标记本身的长度随 omitted 的位数变化。
  let tailStart = base.length;
  let dropped = 0;
  for (let i = 0; i < 6; i++) {
    const markerLen = markerFor(omitted + dropped).length;
    const tailLen = Math.max(0, limit - headEnd - markerLen);
    tailStart = Math.max(headEnd, base.length - tailLen);
    if (tailStart < base.length && tailStart > headEnd && isLowSurrogate(base.charCodeAt(tailStart))) {
      tailStart += 1;
    }
    if (tailStart < base.length) {
      const nlTail = base.indexOf('\n', tailStart);
      if (nlTail >= 0 && nlTail - tailStart <= 2048 && nlTail + 1 <= base.length) tailStart = nlTail + 1;
    }
    // 头尾不能重叠；旧标记落在被丢弃区间时不重复计入 omitted。
    if (tailStart < headEnd) tailStart = headEnd;
    let overlap = 0;
    if (priorStart >= 0) {
      const s = Math.max(headEnd, priorStart);
      const e = Math.min(tailStart, priorEnd);
      if (e > s) overlap = e - s;
    }
    const nextDropped = Math.max(0, tailStart - headEnd - overlap);
    if (nextDropped === dropped) break;
    dropped = nextDropped;
  }

  const totalOmitted = omitted + dropped;
  const marker = markerFor(totalOmitted);
  let tail = base.slice(tailStart);
  // 兜底：极端 limit/head 组合下保证总长不超过上限。
  const overflow = headEnd + marker.length + tail.length - limit;
  if (overflow > 0) {
    tail = tail.slice(overflow);
    if (tail.length && isLowSurrogate(tail.charCodeAt(0))) tail = tail.slice(1);
  }
  return { text: base.slice(0, headEnd) + marker + tail, omitted: totalOmitted };
}

export function appendCommandOutput(prev, omitted = 0, delta = '', opts = {}) {
  const limit = opts.limit ?? COMMAND_OUTPUT_LIMIT;
  const trimAt = opts.trimAt ?? Math.floor(limit * 1.5);
  const joined = (prev == null ? '' : String(prev)) + (delta == null ? '' : String(delta));
  if (joined.length <= trimAt) return { text: joined, omitted: omitted || 0 };
  return trimCommandOutput(joined, { ...opts, omitted: omitted || 0 });
}
