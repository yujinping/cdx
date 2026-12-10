// 分支行「用量」胶囊的三选一：累计 tok / 缓存命中 / 上下文占比。
// 只拼文案与图标，不碰 DOM，方便 node --test 直接跑。

/** token 数的短写法，与 app.js 的 fmtNum 同一套规则。 */
export function fmtTokens(n) {
  const v = Number(n);
  if (!Number.isFinite(v) || v <= 0) return '';
  if (v >= 1e6) return `${(v / 1e6).toFixed(1)}M`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return String(Math.round(v));
}

function exact(n) {
  return Number(n || 0).toLocaleString('en-US');
}

/** 上下文占比：一位小数；只有真正满了才显示 100%，不把 99.96 四舍五入上去。 */
export function pctLabel(pct) {
  const p = Math.max(0, Math.min(100, Number(pct) || 0));
  return p >= 100 ? '100%' : `${p.toFixed(1)}%`;
}

/**
 * 三个用量选项。三项总是都返回，`available` 表示当前有没有值：
 * 菜单只列可用的，触发器在没有可选项时隐藏。
 *
 * @param {{tokens?:number, hit?:{label:string,input:number,cached:number,scope?:string}|null,
 *          ctx?:{pct:number,used:number,win:number}|null}} input
 */
export function usageChoices({ tokens = 0, hit = null, ctx = null } = {}) {
  const tok = fmtTokens(tokens);
  const choices = [{
    value: 'tokens',
    available: !!tok,
    label: tok ? `${tok} tok` : '累计 tok',
    menuLabel: tok ? `累计 tok ${tok}` : '累计 tok',
    tip: tok ? `本次会话累计 ${exact(tokens)} tokens` : '',
    tone: '',
    icon: tok ? TOKENS_ICON : '',
  }];

  if (hit) {
    const uncached = Math.max(0, Number(hit.input || 0) - Number(hit.cached || 0));
    const scope = hit.scope || '本轮';
    choices.push({
      value: 'cache',
      available: true,
      label: `缓存命中 ${hit.label}`,
      menuLabel: `缓存命中 ${hit.label}`,
      tip: `${scope}输入 ${fmtTokens(hit.input)} tokens：缓存 ${fmtTokens(hit.cached)} / 未缓存 ${fmtTokens(uncached)}，命中 ${hit.label}；长上下文前缀命中时接近 100% 属正常`,
      tone: '',
      icon: CACHE_ICON,
    });
  } else {
    choices.push({ value: 'cache', available: false, label: '缓存命中 —', menuLabel: '缓存命中 —', tip: '', tone: '', icon: '' });
  }

  if (ctx) {
    const pct = Math.max(0, Math.min(100, Number(ctx.pct) || 0));
    const label = pctLabel(pct);
    choices.push({
      value: 'ctx',
      available: true,
      label,
      menuLabel: `上下文 ${label}`,
      tip: `本轮输入 ${fmtTokens(ctx.used)} / ${fmtTokens(ctx.win)} tokens（不含生成输出）`,
      tone: pct >= 92 ? 'bad' : pct >= 75 ? 'warn' : '',
      icon: usageIcon('ctx', pct),
    });
  } else {
    choices.push({ value: 'ctx', available: false, label: '上下文 —', menuLabel: '上下文 —', tip: '', tone: '', icon: '' });
  }

  return choices;
}

/**
 * 决定当前显示哪一项：保存的选择可用就用它；否则退回第一个有值的项
 * （不覆盖保存值，数据回来后自动回到所选）；都没有返回空串。
 */
export function resolveStatPick(saved, choices = []) {
  const available = choices.filter((c) => c.available);
  if (!available.length) return '';
  if (saved && available.some((c) => c.value === saved)) return saved;
  return available[0].value;
}

const TOKENS_ICON = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><ellipse cx="8" cy="3.8" rx="5.2" ry="2.1" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M2.8 3.8v8.4c0 1.2 2.3 2.1 5.2 2.1s5.2-.9 5.2-2.1V3.8M2.8 8c0 1.2 2.3 2.1 5.2 2.1s5.2-.9 5.2-2.1" fill="none" stroke="currentColor" stroke-width="1.3"/></svg>';
// 缓存命中：芯片（内存条）轮廓 + 引脚，避免和「刷新/重试」的环形箭头混淆。
const CACHE_ICON = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><rect x="4.4" y="4.4" width="7.2" height="7.2" rx="1.6" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M6.4 2.2v2.2M9.6 2.2v2.2M6.4 11.6v2.2M9.6 11.6v2.2M2.2 6.4h2.2M2.2 9.6h2.2M11.6 6.4h2.2M11.6 9.6h2.2" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>';

/** 胶囊图标；上下文是环形进度，按占比填充。 */
export function usageIcon(value, pct = 0) {
  if (value === 'tokens') return TOKENS_ICON;
  if (value === 'cache') return CACHE_ICON;
  if (value !== 'ctx') return '';
  const p = Math.max(0, Math.min(100, Number(pct) || 0));
  const dash = `${p.toFixed(1)} ${(100 - p).toFixed(1)}`;
  return `<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" stroke-width="1.4" stroke-opacity=".28"/><circle cx="8" cy="8" r="5.6" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" pathLength="100" stroke-dasharray="${dash}" transform="rotate(-90 8 8)"/></svg>`;
}
