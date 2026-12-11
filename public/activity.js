/* 会话区「过程」分组与活动条：纯函数，便于 node --test。
 * 只依赖 item 形状，不碰 DOM；运行中的文案与计时也在这里生成。 */

const FOCUS_TYPES = new Set(['userMessage', 'systemError', 'systemNote', 'contextCompaction']);

function camel(s) {
  return String(s || '').replace(/[_-]+([a-z])/g, (_, c) => c.toUpperCase());
}

function isCommentaryPhase(phase) {
  const p = camel(phase);
  return p === 'commentary' || p === 'partialAnswer';
}

function textOf(value) {
  if (Array.isArray(value)) return value.filter(Boolean).join('\n');
  return String(value || '');
}

function reasoningText(it) {
  return `${textOf(it?.summaryText ?? it?.summary)}\n${textOf(it?.contentText ?? it?.content)}`.trim();
}

function commandText(it) {
  if (Array.isArray(it?.command)) return it.command.join(' ');
  return String(it?.command || '');
}

function shorten(text, max = 40) {
  const s = String(text || '').replace(/\s+/g, ' ').trim();
  return s.length > max ? `${s.slice(0, max - 1)}…` : s;
}

function baseName(path) {
  const p = String(path || '');
  return p.split(/[\\/]+/).filter(Boolean).pop() || p;
}

function commandIntent(it) {
  const action = Array.isArray(it?.commandActions) ? it.commandActions[0] : null;
  if (action?.type === 'search') {
    const q = shorten(action.query, 26);
    return q ? `搜索「${q}」` : '搜索文件';
  }
  if (action?.type === 'read') {
    const name = action.name || baseName(action.path);
    return name ? `读取 ${shorten(name, 30)}` : '读取文件';
  }
  if (action?.type === 'listFiles') {
    const name = action.path ? baseName(action.path) : '';
    return name ? `查看目录 ${shorten(name, 24)}` : '查看目录';
  }
  const cmd = commandText(it);
  if (/\bgit\s+status\b/.test(cmd)) return '查看 Git 状态';
  if (/\bgit\s+diff\b/.test(cmd)) return '查看 Git 改动';
  if (/\bgit\s+log\b/.test(cmd)) return '查看 Git 历史';
  if (/\bgit\s+add\b/.test(cmd)) return '暂存 Git 改动';
  if (/\bgit\s+commit\b/.test(cmd)) return '提交 Git 改动';
  if (/\b(?:go\s+test|npm\s+test|pnpm\s+test|yarn\s+test|pytest|jest|vitest)\b/.test(cmd)) return '运行测试';
  if (/\b(?:go\s+build|npm\s+run\s+build|pnpm\s+build|yarn\s+build|make)\b/.test(cmd)) return '构建项目';
  if (/\b(?:npm|pnpm|yarn)\s+(?:install|add)\b|\bgo\s+mod\s+(?:download|tidy)\b/.test(cmd)) return '安装依赖';
  if (/\b(?:ls|find|tree)\b/.test(cmd)) return '查看目录';
  if (/\b(?:cat|head|tail|less|sed)\b/.test(cmd)) return '查看文件';
  if (/\b(?:rg|grep|ag|ack)\b/.test(cmd)) return '搜索代码';
  if (/\b(?:curl|wget)\b/.test(cmd)) return '网络请求';
  if (/\bmkdir\b/.test(cmd)) return '创建目录';
  if (/\bmv\b/.test(cmd)) return '移动文件';
  if (/\bcp\b/.test(cmd)) return '复制文件';
  if (/\brm\b/.test(cmd)) return '删除文件';
  if (/\bchmod\b/.test(cmd)) return '修改权限';
  return '执行命令';
}

function isRunning(it) {
  if (!it) return false;
  if (it._streaming) return true;
  const st = camel(it.status);
  if (st === 'inProgress' || st === 'running' || st === 'pendingInit') return true;
  if (it.members && typeof it.members.values === 'function') {
    for (const m of it.members.values()) {
      const ms = camel(m?.status);
      if (ms === 'running' || ms === 'pendingInit') return true;
    }
  }
  return false;
}

function isFailed(it) {
  const st = camel(it?.status);
  if (st === 'failed' || st === 'declined' || st === 'errored') return true;
  if (it?.members && typeof it.members.values === 'function') {
    for (const m of it.members.values()) {
      if (camel(m?.status) === 'failed') return true;
    }
  }
  return false;
}

export function itemRole(it) {
  const type = camel(it?.type);
  if (!type) return 'skip';
  if (FOCUS_TYPES.has(type)) return 'focus';
  if (type === 'agentMessage') {
    if (!isCommentaryPhase(it.phase)) return 'focus';
    return String(it.text || '').trim() ? 'process' : 'skip';
  }
  if (type === 'reasoning') return reasoningText(it) ? 'process' : 'skip';
  if (type === 'plan') return String(it.text || '').trim() ? 'process' : 'skip';
  return 'process';
}

export function activityGroups(order, items) {
  const get = (id) => (items && typeof items.get === 'function' ? items.get(id) : items?.[id]);
  const groups = [];
  let run = [];
  const flush = () => {
    if (!run.length) return;
    groups.push({ key: `act:${run[0]}`, itemIds: run });
    run = [];
  };
  for (const id of order || []) {
    const it = get(id);
    if (!it) continue;
    const role = itemRole(it);
    if (role === 'skip') continue;
    if (role === 'focus') {
      flush();
      continue;
    }
    run.push(id);
  }
  flush();
  return groups;
}

function fileCount(it) {
  if (camel(it?.type) === 'imageGeneration') return 1;
  const n = Array.isArray(it?.changes) ? it.changes.length : 0;
  return n || 1;
}

function durationOf(it) {
  const d = Number(it?.durationMs || 0);
  if (d > 0) return d;
  const start = Number(it?.startedAtMs || 0);
  const end = Number(it?.completedAtMs || 0);
  return start > 0 && end > start ? end - start : 0;
}

export function activitySummary(items) {
  const list = (Array.isArray(items) ? items : []).filter((it) => itemRole(it) !== 'skip');
  const counts = {};
  const bump = (k, n = 1) => { counts[k] = (counts[k] || 0) + n; };
  let running = false;
  let failed = 0;
  let durationMs = 0;
  for (const it of list) {
    const type = camel(it.type);
    if (isRunning(it)) running = true;
    if (isFailed(it)) failed += 1;
    durationMs += durationOf(it);
    if (type === 'reasoning') bump('reasoning');
    else if (type === 'agentMessage') bump('commentary');
    else if (type === 'commandExecution') bump('command');
    else if (type === 'fileChange' || type === 'imageGeneration') bump('file', fileCount(it));
    else if (type === 'mcpToolCall' || type === 'dynamicToolCall') bump('tool');
    else if (type === 'webSearch') bump('search');
    else if (type === 'team') bump('team');
    else if (type === 'plan') bump('plan');
    else bump('other');
  }
  const bits = ['过程'];
  const add = (n, label) => { if (counts[n]) bits.push(`${label} ${counts[n]}`); };
  add('reasoning', '思考');
  add('commentary', '进展');
  add('command', '命令');
  add('file', '文件');
  add('tool', '工具');
  add('search', '搜索');
  add('team', '团队');
  add('plan', '计划');
  add('other', '其他');
  if (!running) {
    const dur = clock(durationMs);
    if (dur && durationMs >= 1000) bits.push(`用时 ${clockText(durationMs)}`);
  }
  return { counts, running, failed, durationMs, label: bits.join(' · ') };
}

export function latestStep(items) {
  const list = Array.isArray(items) ? items : [];
  for (let i = list.length - 1; i >= 0; i--) {
    const it = list[i];
    const type = camel(it?.type);
    if (itemRole(it) !== 'process') continue;
    if (type === 'commandExecution') return commandIntent(it);
    if (type === 'agentMessage') {
      const line = String(it.text || '').split('\n').map((s) => s.trim()).find(Boolean) || '进展';
      return shorten(line);
    }
    if (type === 'reasoning') return isRunning(it) ? '思考中' : '思考';
    if (type === 'fileChange') return `写入 ${fileCount(it)} 个文件`;
    if (type === 'imageGeneration') return '生成图片';
    if (type === 'mcpToolCall' || type === 'dynamicToolCall') {
      return `调用 ${it.tool || it.name || '工具'}`;
    }
    if (type === 'webSearch') return `联网搜索：${shorten(it.query || '', 30)}`;
    if (type === 'team') return '等待子智能体';
    if (type === 'plan') return '更新计划';
    if (type === 'imageView') return '查看图片';
    return shorten(type || '过程');
  }
  return '';
}

export function activeItem(items) {
  const list = Array.isArray(items) ? items : [];
  for (let i = list.length - 1; i >= 0; i--) {
    if (isRunning(list[i])) return list[i];
  }
  return null;
}

export function elapsedMs(items, now, turnStartedAt) {
  let start = 0;
  for (const it of Array.isArray(items) ? items : []) {
    const s = Number(it?.startedAtMs || 0);
    if (s > 0 && (!start || s < start)) start = s;
  }
  if (!start) start = Number(turnStartedAt || 0);
  if (!start) return 0;
  return Math.max(0, Number(now || 0) - start);
}

function clockText(ms) {
  const total = Math.max(0, Math.round(Number(ms || 0) / 1000));
  if (total < 60) return `${total}s`;
  const m = Math.floor(total / 60);
  const s = total % 60;
  if (m < 60) return `${m}m${s ? ` ${s}s` : ''}`;
  const h = Math.floor(m / 60);
  return `${h}h${m % 60 ? ` ${m % 60}m` : ''}`;
}

function clock(ms) {
  const total = Math.max(0, Math.floor(Number(ms || 0) / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const ss = String(s).padStart(2, '0');
  return h ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}

export function activityClock(ms) {
  return clock(ms);
}

export function activityStepText({ running, active, elapsedMs: elapsed = 0, hasOutput = false } = {}) {
  if (!running) return '';
  if (!active) return '思考中…';
  if (camel(active.type) === 'reasoning') return '思考中…';
  const step = latestStep([active]) || '运行中';
  if (camel(active.type) === 'commandExecution' && !hasOutput && elapsed >= 10000) {
    return '暂无输出';
  }
  return `运行中：${step}`;
}

export function activityLiveText({ running, active, elapsedMs: elapsed = 0, hasOutput = false } = {}) {
  if (!running) return '';
  const time = clock(elapsed);
  if (!active) return `思考中… · ${time}`;
  const step = latestStep([active]) || '运行中';
  if (camel(active.type) === 'commandExecution' && !hasOutput && elapsed >= 10000) {
    return `已运行 ${time} · 暂无输出`;
  }
  return `运行中：${step} · ${time}`;
}
