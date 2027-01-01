/* 模型三元组（source + provider + 模型）的纯函数：键、分组、保存值迁移与查询。
   身份是有序三元组，绝不从模型名反查 provider / 来源；浏览器与 Node 测试共用。 */

function pairOf(x) {
  if (!x) return null;
  return {
    source: x.source || '',
    provider: x.provider || '',
    model: x.model ?? x.value ?? '',
  };
}

function modelOf(m) {
  return m?.value ?? m?.model ?? '';
}

/* 命中项的规范三元组；旧条目没有 source 时按空来源处理。 */
function choiceOf(m) {
  return { source: m?.source || '', provider: m?.provider || '', model: modelOf(m) };
}

/* JSON 数组键：来源、provider 或模型名里含分隔符也不会撞车。 */
export function key(pair) {
  const p = pairOf(pair) || { source: '', provider: '', model: '' };
  return JSON.stringify([p.source, p.provider, p.model]);
}

export function same(a, b) {
  return !!a && !!b && key(a) === key(b);
}

/* 按 (source, provider) 分组；组值是不透明字符串，叶子 value 是三元组键，selected 标记当前叶子。
   同一 provider 显示名跨来源重复时在组标签追加来源名，不合并来源；disabled 叶子保留原因且不可选。 */
export function group(models, selected) {
  const list = Array.isArray(models) ? models : [];
  const order = [];
  const byGroup = new Map();
  for (const m of list) {
    if (!m) continue;
    // 不可用但可登录的托管来源没有模型 id，仍要成组以便给出登录动作。
    if (!modelOf(m) && !(m.disabled && m.loginSupported && m.instance)) continue;
    const source = m.source || '';
    const provider = m.provider || '';
    const groupKey = JSON.stringify([source, provider]);
    if (!byGroup.has(groupKey)) {
      byGroup.set(groupKey, {
        value: groupKey,
        source,
        sourceLabel: m.sourceLabel || '',
        provider,
        label: m.providerLabel || provider || 'provider 未确认',
        options: [],
        seen: new Set(),
      });
      order.push(groupKey);
    }
    const g = byGroup.get(groupKey);
    if (!g.sourceLabel && m.sourceLabel) g.sourceLabel = m.sourceLabel;
    const leafKey = key(m);
    if (g.seen.has(leafKey)) continue;
    g.seen.add(leafKey);
    const model = modelOf(m);
    const baseDescription = m.disabled ? (m.disabledReason || m.description || '') : (m.description || '');
    const capabilities = capabilitySummary(m);
    g.options.push({
      ...m,
      source,
      sourceLabel: m.sourceLabel || g.sourceLabel,
      value: leafKey,
      label: m.label || model,
      provider,
      model,
      desc: [baseDescription, capabilities].filter(Boolean).join(' · '),
      disabled: !!m.disabled,
      disabledReason: m.disabledReason || '',
      selected: same(m, selected),
    });
  }
  const labelUse = new Map();
  for (const k of order) {
    const g = byGroup.get(k);
    labelUse.set(g.label, (labelUse.get(g.label) || 0) + 1);
  }
  const groups = order.map((k) => {
    const g = byGroup.get(k);
    delete g.seen;
    if (g.label && labelUse.get(g.label) > 1) {
      const tag = g.sourceLabel || g.source || (g.provider && g.provider !== g.label ? g.provider : '');
      if (tag) g.label = `${g.label}（${tag}）`;
    }
    return g;
  });
  const finalUse = new Map();
  for (const g of groups) finalUse.set(g.label, (finalUse.get(g.label) || 0) + 1);
  for (const g of groups) {
    if (finalUse.get(g.label) > 1 && g.provider && !g.label.includes(g.provider)) {
      g.label = `${g.label}（${g.provider}）`;
    }
  }
  // 不可用的 cdx 管理账号在组内多一项「登录」动作，点击走设备码授权。
  for (const g of groups) {
    const needsLogin = g.options.find((o) => o.disabled && o.loginSupported && o.instance);
    if (!needsLogin) continue;
    g.options.push({
      value: `login:${needsLogin.instance}`,
      label: `登录 ${g.sourceLabel || needsLogin.instance}…`,
      desc: '在浏览器中完成账号授权',
      action: 'login',
      instance: needsLogin.instance,
      source: g.source,
      sourceLabel: g.sourceLabel,
      provider: g.provider,
      providerLabel: needsLogin.providerLabel,
      model: '',
      selected: false,
    });
  }
  for (const g of groups) {
    for (const o of g.options) {
      const base = o.providerLabel || o.provider || 'provider 未确认';
      const duplicate = labelUse.get(base) > 1;
      const tag = g.sourceLabel || g.source || (o.provider && o.provider !== base ? o.provider : '');
      o.providerDisplay = duplicate && tag ? `${base} · ${tag}` : base;
      o.groupValue = g.value;
    }
  }
  return groups;
}

function capabilitySummary(model) {
  const labels = { supported: '支持', unknown: '未知', unsupported: '不支持' };
  const text = (value) => labels[value] || value || '';
  return [
    model.visionInput ? `视觉：${text(model.visionInput)}` : '',
    model.functionTools ? `函数工具：${text(model.functionTools)}` : '',
    model.customTools ? `自定义工具：${text(model.customTools)}` : '',
  ].filter(Boolean).join(' · ');
}

/* 保存值迁移：三元组精确匹配优先；旧 {provider, model} 只在跨来源唯一命中时接收；
   旧 model 字符串只在 fallback provider 下唯一命中时接收，并把命中项的 source 写入返回值。
   失效回到 fallback 的三元组，再 isDefault / 第一项。 */
export function migrate(savedPair, savedModel, models, fallback) {
  const list = Array.isArray(models) ? models : [];
  const fb = pairOf(fallback) || { source: '', provider: '', model: '' };
  if (savedPair) {
    const sp = pairOf(savedPair);
    if (sp?.model) {
      if (sp.source) {
        const hit = list.find((m) => same(m, sp));
        if (hit) return choiceOf(hit);
      } else {
        const hits = list.filter((m) => (m.provider || '') === sp.provider && modelOf(m) === sp.model);
        if (hits.length === 1) return choiceOf(hits[0]);
      }
    }
  }
  if (savedModel) {
    const hits = list.filter((m) => (m.provider || '') === fb.provider && modelOf(m) === savedModel);
    if (hits.length === 1) return choiceOf(hits[0]);
  }
  if (fb.model) {
    const hit = list.find((m) => same(m, fb));
    if (hit) return choiceOf(hit);
    if (!fb.source) {
      const hits = list.filter((m) => (m.provider || '') === fb.provider && modelOf(m) === fb.model);
      if (hits.length === 1) return choiceOf(hits[0]);
      const baseHit = hits.find((m) => (m.source || '') === 'base');
      if (baseHit) return choiceOf(baseHit);
    }
    return fb;
  }
  const def = list.find((m) => m.isDefault) || list[0];
  return def ? choiceOf(def) : null;
}

/* 查询返回全部命中：每个词都要命中来源 / provider / 模型及各自显示名之一。
   不自行取第一项，歧义由调用方处理。 */
export function matches(query, models) {
  const q = String(query || '').trim().toLowerCase();
  if (!q) return [];
  const tokens = q.split(/\s+/);
  return (Array.isArray(models) ? models : []).filter((m) => {
    const fields = [m.provider, m.providerLabel, m.source, m.sourceLabel, m.value, m.model, m.label]
      .map((f) => String(f || '').toLowerCase());
    return tokens.every((t) => fields.some((f) => f.includes(t)));
  });
}

export const CdxModelPair = { pairOf, key, same, group, migrate, matches };
globalThis.CdxModelPair = CdxModelPair;
