// 子智能体「只读回放」渲染：把 thread/read 拿到的 items 拼成一段无需交互状态的 HTML。
// 纯字符串函数，便于 node --test；展开/收起一律用原生 <details>。

import { escapeHtml as esc, renderMarkdown, renderDiff, ansiToHtml } from './md.js';
import { splitThink } from './think.js';

const MAX_OUTPUT = 6000;

function commandText(it) {
  if (Array.isArray(it.command)) return it.command.join(' ');
  return String(it.command || '');
}

function statusPill(status) {
  const s = String(status || '');
  const cls = s === 'completed' ? 'ok' : (s === 'failed' || s === 'declined') ? 'bad' : (s === 'inProgress' ? 'wait' : '');
  const label = { inProgress: '运行中', completed: '完成', failed: '失败', declined: '已拒绝' }[s] || s || '—';
  return `<span class="pill ${cls}">${esc(label)}</span>`;
}

function textOfUser(content) {
  const parts = Array.isArray(content) ? content : [];
  const text = parts.filter((c) => c && c.type === 'text').map((c) => c.text || '').join('\n');
  const media = parts.filter((c) => c && c.type !== 'text').length;
  return { text, media };
}

function tail(text, max = MAX_OUTPUT) {
  const s = String(text || '');
  if (s.length <= max) return { text: s, cut: false };
  return { text: s.slice(s.length - max), cut: true };
}

function agentMessageHtml(it) {
  const raw = String(it.text || '');
  const t = splitThink(raw);
  const think = t.hasThink
    ? `<details class="av-think"><summary>✦ ${t.open ? '思考中…' : '思考过程'} · ${t.thinking.length} 字</summary><pre class="av-pre">${esc(t.thinking)}</pre></details>`
    : '';
  const answer = t.answer
    ? `<div class="av-answer md">${renderMarkdown(t.answer)}</div>`
    : '';
  if (!think && !answer) return '';
  return `<div class="av-msg agent">${think}${answer}</div>`;
}

function commandHtml(it) {
  const out = tail(it.aggregatedOutput || '');
  const dur = Number(it.durationMs) > 0 ? ` · ${(Number(it.durationMs) / 1000).toFixed(1)}s` : '';
  const exit = it.exitCode != null ? ` · exit ${esc(String(it.exitCode))}` : '';
  const cmd = commandText(it);
  return `<div class="av-cmd">
    <div class="av-cmd-head">${statusPill(it.status)}<code class="av-cmd-text" title="${esc(cmd)}">${esc(cmd)}</code><span class="av-meta">${dur}${exit}</span></div>
    ${out.text ? `<pre class="av-pre av-out">${ansiToHtml(out.text)}</pre>` : '<div class="av-meta">（无输出）</div>'}
    ${out.cut ? `<div class="av-meta">（只显示末尾 ${MAX_OUTPUT} 字符）</div>` : ''}
  </div>`;
}

function fileChangeHtml(it) {
  const changes = Array.isArray(it.changes) ? it.changes : [];
  const rows = changes.map((c) => {
    const kind = typeof c.kind === 'string' ? c.kind : (c.kind?.type || 'update');
    const diff = c.diff ? `<div class="av-diff">${renderDiff(c.diff)}</div>` : '';
    return `<details class="av-file"><summary><span class="pill">${esc(kind)}</span> ${esc(c.path || '')}</summary>${diff}</details>`;
  }).join('');
  return `<div class="av-cmd"><div class="av-cmd-head">${statusPill(it.status)}<span class="av-cmd-text">文件改动 · ${changes.length} 个</span></div>${rows || '<div class="av-meta">没有改动内容</div>'}</div>`;
}

function toolHtml(it) {
  const name = [it.server, it.tool || it.name].filter(Boolean).join(' · ');
  const body = JSON.stringify(it.result ?? it.arguments ?? it.error ?? {}, null, 2);
  return `<details class="av-cmd av-tool"><summary>${statusPill(it.status)} <code>${esc(name || '工具')}</code></summary><pre class="av-pre">${esc(body.slice(0, MAX_OUTPUT))}</pre></details>`;
}

function collabLineHtml(it) {
  if (it.type === 'subAgentActivity') {
    const name = String(it.agentPath || it.agentThreadId || '').split('/').filter(Boolean).pop() || '';
    return `<div class="av-line">${esc(it.kind || 'activity')} · ${esc(name)}</div>`;
  }
  const targets = (it.receiverThreadIds || []).length;
  return `<div class="av-line">协作调用 ${esc(it.tool || '')}${targets ? ` · ${targets} 个目标` : ''}</div>`;
}

/**
 * @param {Array} items thread/read 返回的 items（v2 shape）
 * @returns {{html:string, counts:Record<string,number>}}
 */
export function transcriptHtml(items) {
  const list = Array.isArray(items) ? items : [];
  const counts = {};
  const html = list.map((it) => {
    const type = String(it?.type || '');
    counts[type] = (counts[type] || 0) + 1;
    switch (type) {
      case 'userMessage': {
        const { text, media } = textOfUser(it.content);
        const extra = media ? `<div class="av-meta">${media} 个附件</div>` : '';
        return `<div class="av-msg user"><div class="av-role">任务</div><div class="av-text">${esc(text).replace(/\n/g, '<br>')}${extra}</div></div>`;
      }
      case 'agentMessage':
        return agentMessageHtml(it);
      case 'reasoning': {
        const text = [...(it.summary || []), ...(it.content || [])].filter(Boolean).join('\n');
        if (!text.trim()) return '';
        return `<details class="av-think"><summary>✦ 思考过程 · ${text.length} 字</summary><pre class="av-pre">${esc(text)}</pre></details>`;
      }
      case 'commandExecution':
        return commandHtml(it);
      case 'fileChange':
        return fileChangeHtml(it);
      case 'mcpToolCall':
      case 'dynamicToolCall':
        return toolHtml(it);
      case 'webSearch':
        return `<div class="av-line">联网搜索：${esc(it.query || '')}</div>`;
      case 'contextCompaction':
        return '<div class="av-line">上下文已压缩</div>';
      case 'collabAgentToolCall':
      case 'subAgentActivity':
        return collabLineHtml(it);
      default:
        return '';
    }
  }).filter(Boolean);
  return { html: html.join('\n'), counts };
}

/** 给顶部摘要用：这个子智能体干了多少活。 */
export function transcriptStats(counts) {
  const c = counts || {};
  const bits = [];
  if (c.commandExecution) bits.push(`${c.commandExecution} 条命令`);
  if (c.fileChange) bits.push(`${c.fileChange} 次改动`);
  if (c.agentMessage) bits.push(`${c.agentMessage} 段回复`);
  if (c.reasoning) bits.push(`${c.reasoning} 段思考`);
  if (c.mcpToolCall || c.dynamicToolCall) bits.push(`${(c.mcpToolCall || 0) + (c.dynamicToolCall || 0)} 次工具`);
  return bits.join(' · ');
}


/** 最终答复对应的那条 agentMessage（置顶卡片用它，正文里就不再重复渲染）。 */
export function finalAnswerItem(items) {
  const list = Array.isArray(items) ? items : [];
  for (let i = list.length - 1; i >= 0; i--) {
    const it = list[i];
    if (it?.type !== 'agentMessage') continue;
    if (splitThink(it.text || '').answer.trim()) return it;
  }
  return null;
}

/** 子智能体的最终答复：最后一条 agentMessage 的回答部分（去掉 think 块）。 */
export function finalAnswer(items) {
  const it = finalAnswerItem(items);
  return it ? splitThink(it.text || '').answer.trim() : '';
}
