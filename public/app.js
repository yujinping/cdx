'use strict';

import { escapeHtml as esc, renderMarkdown, renderDiff, ansiToHtml } from './md.js';
import { appendCommandOutput, trimCommandOutput } from './cmdcap.js';
import { createLruCache, markdownCacheKey } from './mdcache.js';
import { diagSnapshot } from './diag.js';
import { renderMarkdownPreview } from './mdpreview.js';
import { md2xPreviewURL, md2xLinkTarget, md2xSandbox } from './md2xframes.js';
import {
  DEFAULT_PERMISSION, PERMISSION_PRESETS, defaultPermissionOf, permissionPreset,
  presetFromPolicy, sandboxPolicyFor,
} from './permissions.js';
import { changeKind, collectChanges } from './changes.js';
import { currentCodeEditor, showCodeView, highlightRenderedCode } from './filecm.js';
import {
  normalizeThreadItem, isTeamItem, agentDisplayName, agentDepth, toolMeta,
  statusClass, statusLabel, memberStatusLabel, reduceActivity, reduceCollab,
  teamSummary, sortMembers, durationText, reasoningView, isCommentary,
  taskTitleOf, taskStatusOf, taskStateLabel, aggregateState,
} from './team.js';
import { splitThink, hasThinkMarkup, thinkPreview, thinkChars } from './think.js';
import { transcriptHtml, transcriptStats, finalAnswer, finalAnswerItem } from './agentview.js';
import {
  clampPan, zoomAt, panBounds, pinchScale, distance, midpoint,
} from './zoom.js';
import {
  usageChoices, resolveStatPick, usageIcon,
} from './stats.js';
import { menuHtml } from './sidemenu.js';
import { mergeThreadRecord, normalizeThreads, orderThreads } from './threadorder.js';
import { shouldKeepTitle } from './titlepolicy.js';
import { selectionMenuItems, selectionSnapshot } from './selectionmenu.js';
import {
  codeMirrorSelection, formatSourceReference, insertReferenceIntoDraft, lineRangeAtOffsets,
} from './sourceref.js';
import {
  clipboardImageName, clipboardPastePlan, editMenuState, replaceTextRange, deleteTextRange, useNativeContextMenu,
} from './contextmenu.js';
import { extractPlainFileRefs, parseInlineFileRef } from './filelinks.js';
import { relativePathForCopy } from './pathmenu.js';
import { fileTabPath, tabHtml, defaultFpTab, orderFpTabs } from './fptabs.js';
import { convoTabHtml, convoTabAfterClose } from './convo-tabs.js';
import { treeRows, treeKey } from './filetree.js';
import { conventionalFileBadge, conventionalFileRole } from './fileicons.js';
import {
  itemRole, activityGroups, activitySummary, activeItem, elapsedMs,
  activityClock, activityStepText,
} from './activity.js';
import { workspaceChoices } from './workspaces.js';
import { pinnedMaxOf, moveWorkspace } from './wspins.js';
import {
  attentionGroups, attentionReadLimitOf, enqueueRead, removeRead,
  READ_LIMIT_OPTIONS, trimReadQueue,
} from './attentionview.js';
import {
  buildWorkspaceTree, isAncestor, parentPath, hasExpandedWorkspace, rowKey, diffRows, treeFlatten,
} from './wstree.js';
import { normalizeWorkspaceSessionLimit, workspaceSessionCount, workspaceThreadView } from './threadwindow.js';
import {
  HISTORY_WINDOW_TURNS, turnsPageParams, pageTurnsAsc, mergeOlderTurns, mergeLatestTurns,
  turnCountText, trimWindowTurns, slimTurns,
} from './threadpage.js';
import { rowCenterCss, localRowCenterCss } from './topbar.js';
import { neighborSession } from './shortcuts.js';
import { themeIcon, panelIcon, workspaceIcon } from './brandicons.js';
import {
  collectArtifacts, artifactCandidates, findArtifactSpans,
  normalizeArtifactPath, snapshotGitFiles, diffGitArtifacts, mergeArtifacts,
  sortArtifactsForDock, pushArtifactTurn, parseArtifactTurns,
} from './artifacts.js';
import { createArtifactTracker } from './artifacttracker.js';
import { compatibleOpeners, currentOpener as resolveCurrentOpener, openerKind, isBrowserOpener } from './openers.js';
import { CdxModelPair } from './modelpair.js';

/* The app can be mounted under a path prefix (e.g. dsh-auth's
   /<user>/<slug>/). Derive the prefix from the current document URL and use
   it for every absolute API/asset fetch; at the root this is just "/". */
const BASE = (() => {
  const p = location.pathname;
  if (p.endsWith('/')) return p;
  const i = p.lastIndexOf('/');
  return i > 0 ? p.slice(0, i + 1) : '/';
})();

function withBase(path) {
  return path.startsWith('/') ? BASE + path.slice(1) : BASE + path;
}

/* ------------------------------------------------------------------ utils */

function cwdAllowed(p) {
  if (!p) return false;
  const roots = [state.boot?.cwd, ...(state.workspaces || []).map((w) => w.path)].filter(Boolean);
  return roots.some((root) => {
    const base = String(root).replace(/\/+$/, '');
    return p === base || p.startsWith(base + '/');
  });
}

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

function relTime(sec) {
  if (!sec) return '';
  const ms = sec > 1e12 ? sec : sec * 1000;
  const diff = Date.now() - ms;
  if (diff < 0) return '刚刚';
  if (diff < 60e3) return '刚刚';
  if (diff < 3600e3) return `${Math.floor(diff / 60e3)} 分钟前`;
  if (diff < 86400e3) return `${Math.floor(diff / 3600e3)} 小时前`;
  const d = new Date(ms);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

function fmtNum(n) {
  if (n == null || Number.isNaN(n)) return '—';
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}k`;
  return String(n);
}

function debounce(fn, ms) {
  let t = null;
  return (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), ms); };
}

let toastTimer = null;
function toast(msg, ms = 4200) {
  const el = $('#toast');
  if (!el) return;
  el.textContent = msg;
  el.title = msg;
  el.classList.add('show');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove('show'), ms);
}

function cssEsc(s) {
  return String(s).replace(/["\\]/g, '\\$&');
}

let errorBannerState = { retry: null, kind: '' };

function showErrorBanner(message, retry = null, kind = 'operation') {
  const el = $('#error-banner');
  if (!el) return;
  const text = $('#error-banner-text');
  if (text) text.textContent = message || '操作失败';
  const btn = $('#error-banner-retry');
  if (btn) btn.hidden = typeof retry !== 'function';
  errorBannerState = {
    retry: typeof retry === 'function' ? retry : null,
    kind: kind || 'operation',
  };
  el.hidden = false;
}

function hideErrorBanner(kind = '') {
  if (kind && errorBannerState.kind && errorBannerState.kind !== kind) return;
  const el = $('#error-banner');
  if (el) el.hidden = true;
  errorBannerState = { retry: null, kind: '' };
}

function retryErrorBanner() {
  const { retry, kind } = errorBannerState;
  if (typeof retry !== 'function') return;
  hideErrorBanner();
  Promise.resolve().then(retry).catch((err) => {
    reportOperationError(err, retry, kind || 'operation', '重试失败');
  });
}

function reportOperationError(err, retry = null, kind = 'operation', fallback = '操作失败') {
  if (!err || err.name === 'AbortError' || err.cdxBannerShown) return err;
  const message = err.message || fallback;
  showErrorBanner(message, retry, kind);
  try { err.cdxBannerShown = true; } catch { /* ignore */ }
  return err;
}


const LS = {
  get(k, d) { try { const v = localStorage.getItem('codex-web:' + k); return v == null ? d : JSON.parse(v); } catch { return d; } },
  set(k, v) { try { localStorage.setItem('codex-web:' + k, JSON.stringify(v)); } catch { /* ignore */ } },
  del(k) { try { localStorage.removeItem('codex-web:' + k); } catch { /* ignore */ } },
};

/* ------------------------------------------------------------------ state */

/* ------------------------------------------------------- cross-tab signalling */
const TAB_ID = (crypto.randomUUID && crypto.randomUUID()) || `tab-${Math.random().toString(36).slice(2)}`;
const bus = typeof BroadcastChannel === 'function' ? new BroadcastChannel('codex-web') : null;
const remoteBusy = new Map(); // threadId -> last heartbeat of another tab's turn

function broadcast(msg) {
  try { bus?.postMessage({ ...msg, tab: TAB_ID, at: Date.now() }); } catch { /* ignore */ }
}

if (bus) {
  bus.onmessage = (e) => {
    const m = e.data;
    if (!m || m.tab === TAB_ID) return;
    if (m.type === 'busy' && m.threadId) {
      remoteBusy.set(m.threadId, m.at || Date.now());
      if (m.threadId === state.threadId && !state.running) {
        toast('另一个标签页正在这个会话里运行，这里会自动同步它的进度。', 5000);
      }
    } else if (m.type === 'idle' && m.threadId) {
      remoteBusy.delete(m.threadId);
      // Pull the finished turn from the other tab so both views agree.
      if (m.threadId === state.threadId && !state.running) syncActiveThread().catch(() => {});
    }
  };
}

function otherTabBusy(threadId) {
  const at = threadId ? remoteBusy.get(threadId) : null;
  if (!at) return false;
  if (Date.now() - at > 10 * 60 * 1000) { remoteBusy.delete(threadId); return false; }
  return true;
}

const HISTORY_PAGE_TURNS = 40;

/* 完成态 Markdown 的 HTML 按 item id + 内容长度 + 状态/阶段做小型 LRU，切回刚看过的会话直接复用。 */
const markdownHtmlCache = createLruCache(300);
function markdownHtml(id, text, phase = '') {
  const src = String(text ?? '');
  if (!id) return renderMarkdown(src);
  const key = markdownCacheKey(id, src, phase);
  const hit = markdownHtmlCache.get(key);
  if (hit !== undefined) return hit;
  const html = renderMarkdown(src);
  markdownHtmlCache.set(key, html);
  return html;
}

function savedViewMode() {
  const v = LS.get('ws-view', 'tree');
  return v === 'workspace' || v === 'attention' || v === 'tree' ? v : 'tree';
}

const state = {
  fatal: false,
  boot: null,
  threadId: null,
  turnId: null,
  running: false,
  // 本回合开始时间：活动条在条目缺少 startedAtMs 时用它兜底计时。
  turnStartedAt: 0,
  awaiting: false,
  items: new Map(),
  order: [],
  // 被团队块吸收的 item.id → 团队块 id，重建顺序时用来替换。
  absorbed: new Map(),
  historyTurns: [],
  historyCursor: null,
  historyLoading: false,
  // 超过窗口上限、最新一端已被释放时为 true；底部按钮变成「回到最新」。
  historyTailTrimmed: false,
  // 后台标签页只记状态不绘制，回前台按状态补画（见 flushPendingPaint）。
  pendingPaint: new Set(),
  pendingPaintAll: false,
  // 后台期间有全局 UI（侧栏/标题/状态）没画，回前台补一次。
  uiDirty: false,
  switchingTo: null,
  pending: new Map(),
  threads: [],
  nextCursor: null,
  archivedView: false,
  search: '',
  models: [],
  // 当前选择是完整的 (source, provider, model) 三元组；sessionModel 是线程带回的临时目录项。
  modelChoice: null,
  sessionModel: null,
  // 服务端确认过的当前线程 provider / 来源（'' = 未确认）；modelExplicit 表示用户明确选过模型。
  threadProvider: '',
  threadSource: '',
  modelExplicit: false,
  workspaces: [],
  hidden: [],
  expanded: {},
  cwd: '',
  title: '新对话',
  sse: null,
  nearBottom: true,
  queue: [],
  images: [],
  usage: null,
  turnUsage: null,
  compactFallback: 0,
  costPricing: null,
  rateLimits: null,
  threadMeta: {},
  readQueue: [],
  readStates: {},
  // 本标签页里已收到完成事件、但用户还没回去看的会话。
  doneUnread: new Set(),
  connected: false,
  booted: false,
  streamUp: false,
  lastSseAt: 0,
  lastSyncAt: 0,
  mergeSig: '',
  ready: false,
  bannerKinds: new Set(),
  // 分支行「用量」胶囊的环形进度用；paintStats() 每次写入，避免 iconFor 回调再去算。
  usageCtxPct: 0,
  // 侧栏会话排序：updated（服务端最近更新优先）/ name（本地按标题）。
  sort: LS.get('sort', '') === 'name' ? 'name' : 'updated',
  // 左栏工作区显示方式：workspace（扁平）/ tree（按路径成树）/ attention（关注）。
  viewMode: savedViewMode(),
  sessionLimit: normalizeWorkspaceSessionLimit(LS.get('ws-session-limit', null)),
};

const openState = new Map();
const paintTimers = new Map();
// 「过程」组的展开状态：auto（运行中跟随活动条、结束后收起）/ expanded / collapsed。
const activityMode = new Map();

/* 回复正文产物链接：按 turn 缓存产物集合，fileChange/imageGeneration 更新才失效。 */
const artifactCache = new Map();     // turnId -> { version, value: { list, candidates } }
const relinkTimers = new Map();      // turnId -> timeout id（合并同 turn 的多次更新）
const unpreviewable = new Set();     // 右栏曾判定无法预览的绝对路径
let artifactVersion = 0;
const liveArtifacts = createArtifactTracker();
let pendingArtifactBaseline = null;
let artifactGitBusy = false;
let artifactGitQueued = false;
/* 明确文件候选的服务端确认缓存：cwd\0原文路径 -> { abs, rel } | null。 */
const fileRefCache = new Map();
let fileLinkSeq = 0;

function threadKey() {
  return state.threadId || 'new:' + (state.cwd || '');
}

/* ------------------------------------------------------------------ api */

async function api(path, body, opts = {}) {
  const init = { credentials: 'same-origin', headers: { 'X-Codex-Web': '1' } };
  if (body !== undefined) {
    init.method = 'POST';
    init.headers['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  if (opts.signal) init.signal = opts.signal;
  let res;
  try {
    res = await fetch(withBase(path), init);
  } catch (err) {
    if (err?.name === 'AbortError') return { ok: false, aborted: true, error: { message: '请求已取消' } };
    return { ok: false, error: { message: `网络错误：${err.message}` } };
  }
  if (res.status === 401) {
    showFatal('访问令牌无效或会话已过期。请回到终端，复制启动时打印的完整网址（带 ?token=…）重新打开一次。');
    throw new Error('unauthorized');
  }
  const text = await res.text();
  try {
    return JSON.parse(text);
  } catch {
    return { ok: false, error: { message: `HTTP ${res.status}` } };
  }
}

async function rpc(method, params = {}, timeoutMs, opts = {}) {
  // modelSelection 是 cdx 自己的重试元数据，放 body 顶层，绝不进 Codex params。
  const body = { method, params, timeoutMs };
  if (opts.modelSelection) body.modelSelection = opts.modelSelection;
  const j = await api('/api/rpc', body, opts);
  if (!j.ok) {
    const err = new Error(j.error?.message || `${method} 失败`);
    if (j.aborted) err.name = 'AbortError';
    throw err;
  }
  return j.result;
}

async function respond(id, payload) {
  // /api/respond 只读 result / error：载荷必须放进 result（或原样走 error），
  // 否则 decision 等字段会被丢掉，审批一律按未接受处理。
  const body = payload && payload.error !== undefined ? { error: payload.error } : { result: payload };
  const j = await api('/api/respond', { id, ...body });
  if (!j.ok) throw new Error(j.error?.message || '回应失败');
}

/* ------------------------------------------------------------------ fatal */

function showFatal(msg) {
  if (state.fatal) return;
  state.fatal = true;
  const boot = $('#boot');
  if (boot) boot.hidden = true;
  try { state.sse?.close(); } catch { /* ignore */ }
  const box = document.createElement('div');
  box.className = 'fatal';
  box.innerHTML = `<h2>打不开 CDX</h2><p>${esc(msg)}</p>
    <p class="hint">服务端重启后访问令牌会变。回到终端，复制新的完整网址（带 <code>?token=…</code>）重新打开。</p>
    <button class="btn primary" id="fatal-reload">重新加载</button>`;
  document.body.innerHTML = '';
  document.body.appendChild(box);
  $('#fatal-reload')?.addEventListener('click', () => location.reload());
}

/* ------------------------------------------------------------------ theme */
const THEME_KEY = 'theme';

function applyTheme(theme) {
  const t = theme === 'light' ? 'light' : 'dark';
  document.documentElement.dataset.theme = t;
  LS.set(THEME_KEY, t);
  // 安装成 PWA 后窗口边框/标题栏跟随主题。
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', t === 'light' ? '#f7f7f8' : '#2d2d34');
  const btn = $('#btn-theme');
  if (btn) {
    btn.innerHTML = themeIcon(t);
    btn.title = t === 'light' ? '切换到深色' : '切换到浅色';
  }
  // md2x iframe 不重新渲染，只跟随主题消息。
  $$('iframe.fp-md2x-frame').forEach((f) => postMd2xTheme(f, t));
}

function initTheme() {
  const saved = LS.get(THEME_KEY, '');
  // The inline head script already picked system preference; respect an explicit choice.
  if (saved === 'light' || saved === 'dark') applyTheme(saved);
  else applyTheme(document.documentElement.dataset.theme || 'dark');
}

/* ------------------------------------------------------------------ boot */

/* Codex CLI 版本只在页面加载时取一次；没有轮询，刷新页面才会重新读取。 */
async function loadCliVersion() {
  const el = $('#cli-ver');
  if (!el) return;
  try {
    const r = await fetch(withBase('/api/codex-version'), { credentials: 'same-origin' });
    const j = await r.json();
    if (j && j.version) {
      el.textContent = `Codex CLI ${j.version}`;
      if (j.raw) el.title = j.raw;
    } else {
      el.textContent = 'Codex CLI 版本未知';
    }
  } catch {
    el.textContent = 'Codex CLI 版本未知';
  }
}

function hideBoot() {
  const el = $('#boot');
  if (!el) return;
  el.classList.add('done');
  // 淡出结束后整块移出 DOM：节点离树一定触发下层重新合成。只写 hidden 的话，
  // iOS WebKit 会留着遮罩的合成层，下面带模糊的顶栏拿到的是淡出瞬间的快照
  //（看上去顶部一块糊的，点一下左栏按钮才恢复）。
  setTimeout(() => el.remove(), 450);
}

/* 等启动快照和 SSE 都就绪再揭幕；force 用于兜底，绝不把用户永远挡在加载页。 */
function maybeFinishBoot(force = false) {
  if (state.ready) return;
  if (!force && !(state.booted && state.streamUp)) return;
  state.ready = true;
  hideBoot();
  renderBanner();
}

async function boot() {
  initTheme();
  const j = await api('/api/bootstrap');
  if (!j.ok) return showFatal(j.error?.message || '启动 codex app-server 失败');
  state.boot = j;
  state.models = j.models || [];
  state.costPricing = j.pricing || null;
  state.workspaces = Array.isArray(j.workspaces?.workspaces) ? j.workspaces.workspaces : [];
  state.hidden = Array.isArray(j.workspaces?.hidden) ? j.workspaces.hidden : [];
  state.expanded = LS.get('ws-expanded', {}) || {};
  const storedCwd = LS.get('cwd', '');
  state.cwd = cwdAllowed(storedCwd) ? storedCwd : (state.workspaces[0]?.path || j.cwd);
  state.rateLimits = j.rateLimits || null;
  // 右栏有哪些标签由服务端设置决定，启动时先读一次再补齐标签栏。
  await loadSettings();
  applyChangesTabSetting({ restore: true });
  $('#ver').textContent = j.version ? `v${j.version}` : 'local';

  state.ddModel = createDropdown($('#dd-model'), {
    title: '模型',
    onSelect: (v, opt) => {
      if (opt?.action === 'login') {
        startModelLogin(opt.instance);
        return;
      }
      const prev = state.modelChoice;
      setModelChoice({ source: opt?.source || '', provider: opt?.provider || '', model: opt?.model || '' });
      state.modelExplicit = true;
      buildEffortOptions();
      if (prev?.model && !CdxModelPair.same(prev, state.modelChoice)) warnCacheBreak('已换模型：缓存前缀会全部失效，下一轮输入按全价计费；任务切换建议新开会话。');
    },
  });
  state.ddEffort = createDropdown($('#dd-effort'), {
    title: '推理强度（下一条消息生效）',
    onSelect: (v) => {
      LS.set('effort', v);
      warnCacheBreak('已改推理强度：部分上游会视为前缀变化，下一轮可能全价输入。');
    },
  });
  state.ddPerm = createDropdown($('#dd-perm'), {
    title: '权限（新会话与下一条消息生效）',
    icon: SHIELD_SVG,
    onSelect: (v) => requestPermission(v),
  });
  state.ddBranch = createDropdown($('#dd-branch'), {
    title: 'Git 分支（新会话开始前可切换）',
    icon: BRANCH_SVG,
    onSelect: (v) => checkoutBranch(v),
  });
  state.ddWorkspace = createDropdown($('#dd-workspace'), {
    title: '工作区（新会话开始前可切换）',
    icon: workspaceIcon(),
    onSelect: (v) => selectComposerWorkspace(v),
  });
  const wsRoIco = $('#ws-ro-ico');
  if (wsRoIco) wsRoIco.innerHTML = workspaceIcon();
  // 分支行右侧的用量胶囊：累计 tok / 缓存命中 / 上下文占比三选一。
  state.ddUsage = createDropdown($('#stat-usage'), {
    title: '用量',
    iconFor: (v) => usageIcon(v, state.usageCtxPct),
    onSelect: (v) => {
      LS.set('statPick', v);
      paintStats();
    },
  });
  buildModelSelect(j);
  buildEffortOptions();

  buildPermissionOptions();

  paintAuthBadge();
  paintRate();

  const lastThread = LS.get('threadId', '');
  if (lastThread) {
    try {
      await resumeThread(lastThread, { silent: true, keepDraft: true });
    } catch {
      LS.set('threadId', '');
    }
  }
  if (!state.threadId) newThread(false, { focus: false });

  await loadThreads({ reset: true });
  state.connected = true;
  connectSSE();
  wireUI();
  loadCliVersion();
  refreshBranch();
  state.booted = true;
  maybeFinishBoot();
  setTimeout(() => maybeFinishBoot(true), 3500);
  renderBanner();
  updateStatus();

  const pending = Array.isArray(j.pending) ? j.pending : [];
  for (const r of pending) addPending(r);
  paintApprovals();
}

/* ---------------------------------------------------------------- dropdowns */

let ddSeq = 0;

const SHIELD_SVG = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M8 1.7 13.8 3.9v4c0 3.4-2.4 6-5.8 6.8-3.4-.8-5.8-3.4-5.8-6.8v-4L8 1.7Z" fill="currentColor" fill-opacity=".16" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"/><path d="m5.5 8 1.7 1.7 3.3-3.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const BRANCH_SVG = '<svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><circle cx="4.2" cy="3.4" r="1.6" fill="none" stroke="currentColor" stroke-width="1.3"/><circle cx="4.2" cy="12.6" r="1.6" fill="none" stroke="currentColor" stroke-width="1.3"/><circle cx="11.8" cy="5.4" r="1.6" fill="none" stroke="currentColor" stroke-width="1.3"/><path d="M4.2 5v6M11.8 7v.4c0 1.7-1.3 3-3 3H6.6" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"/></svg>';

/**
 * A DSH-style composer dropdown: a quiet chip trigger plus a floating list of
 * labelled options. Deliberately not a native <select>, so the menu can carry
 * descriptions, icons and keyboard navigation that match the rest of the UI.
 */
function createDropdown(host, { title = '', options = [], value = '', icon = '', iconFor, onSelect } = {}) {
  const menuId = `dd-menu-${++ddSeq}`;
  host.classList.add('dd');
  host.innerHTML = `
    <button type="button" class="dd-trigger" aria-haspopup="listbox" aria-expanded="false"
            aria-controls="${menuId}" ${title ? `title="${esc(title)}"` : ''}>
      <span class="dd-ico" aria-hidden="true">${icon || ''}</span>
      <span class="dd-label"></span>
      <span class="dd-chev" aria-hidden="true">›</span>
    </button>
    <div class="dd-menu" id="${menuId}" role="listbox" hidden></div>`;
  const trigger = $('.dd-trigger', host);
  const menu = $('.dd-menu', host);
  const labelEl = $('.dd-label', host);
  let opts = [];
  let current = value;
  let index = -1;
  let open = false;
  // 分组模式：一级是 provider，只展开/收起；叶子才是完整模型对。
  let groups = null;
  const expandedProviders = new Set();

  const currentOption = () => opts.find((o) => o.value === current) || opts[0] || null;

  function rows() {
    if (!groups) return opts.map((opt) => ({ kind: 'leaf', opt }));
    const out = [];
    for (const g of groups) {
      out.push({ kind: 'group', group: g });
      if (expandedProviders.has(g.value)) {
        for (const opt of g.options) out.push({ kind: 'leaf', opt });
      }
    }
    return out;
  }

  function leafHtml(o, i) {
    const disabled = !!o.disabled;
    return `
          <button type="button" class="dd-item dd-leaf${o.value === current ? ' sel' : ''}${o.danger ? ' danger' : ''}${disabled ? ' disabled' : ''}"
                  role="option" aria-selected="${o.value === current}"${disabled ? ' disabled' : ''} data-i="${i}">
            <span class="dd-item-ico" aria-hidden="true">${o.icon || ''}</span>
            <span class="dd-main">
              <span class="dd-item-label">${esc(o.menuLabel || o.label)}</span>
              ${o.desc ? `<span class="dd-item-desc">${esc(o.desc)}</span>` : ''}
            </span>
            <span class="dd-check" aria-hidden="true">✓</span>
          </button>`;
  }

  function groupHtml(g, i) {
    const expanded = expandedProviders.has(g.value);
    const hasCurrent = g.options.some((o) => o.value === current);
    return `
          <button type="button" class="dd-item dd-group${hasCurrent ? ' cur' : ''}" data-i="${i}"
                  aria-expanded="${expanded}"${g.options.length ? '' : ' disabled'}>
            <span class="dd-main">
              <span class="dd-item-label">${esc(g.label)}</span>
              ${g.options.length ? '' : '<span class="dd-item-desc">没有可用模型</span>'}
            </span>
            ${hasCurrent ? '<span class="dd-check" aria-hidden="true">✓</span>' : ''}
            <span class="dd-chev" aria-hidden="true">›</span>
          </button>`;
  }

  function paint() {
    const opt = currentOption();
    host.classList.toggle('danger', !!opt?.danger);
    const providerTag = groups && opt ? `${opt.providerDisplay || opt.providerLabel || opt.provider || 'provider 未确认'} · ` : '';
    labelEl.textContent = opt ? providerTag + opt.label : (host.dataset.placeholder || '');
    labelEl.classList.toggle('placeholder', !opt);
    if (iconFor) {
      const ico = $('.dd-ico', host);
      if (ico) ico.innerHTML = iconFor(current) || '';
    }
    const hint = opt ? (opt.tip || opt.desc || opt.label) : '';
    trigger.title = title && hint ? `${title}：${hint}` : hint;
    // 手机上权限下拉只显示盾牌图标，可见文字被隐藏；显式给按钮一个可读名称，
    // 读屏时仍能听到当前档位（如「权限：完全权限」）。标题里的括号说明只留在
    // tooltip，不进可读名称。
    const name = title.replace(/（[^）]*）/g, '');
    trigger.setAttribute('aria-label', opt
      ? `${name ? `${name}：` : ''}${opt.menuLabel || opt.label}`
      : (name || host.dataset.placeholder || ''));
    const list = rows();
    menu.innerHTML = `<div class="dd-list">${list.length
      ? list.map((row, i) => (row.kind === 'group' ? groupHtml(row.group, i) : leafHtml(row.opt, i))).join('')
      : '<div class="dd-empty">没有可选项</div>'}</div>`;
  }

  function setOptions(next, preferred) {
    groups = null;
    expandedProviders.clear();
    opts = Array.isArray(next) ? next.slice() : [];
    if (preferred !== undefined) current = preferred;
    if (!opts.some((o) => o.value === current)) current = opts[0]?.value || '';
    paint();
  }

  function setGroups(next, preferred) {
    if (!Array.isArray(next)) { setOptions([], preferred); return; }
    groups = next.map((g) => ({ ...g, options: (g.options || []).slice() }));
    opts = groups.flatMap((g) => g.options);
    if (preferred !== undefined) current = preferred;
    if (!opts.some((o) => o.value === current)) current = opts[0]?.value || '';
    const cur = opts.find((o) => o.value === current);
    if (cur) {
      const g = groups.find((gr) => gr.options.some((o) => o.value === cur.value));
      if (g) expandedProviders.add(g.value);
    }
    for (const p of [...expandedProviders]) {
      if (!groups.some((g) => g.value === p)) expandedProviders.delete(p);
    }
    paint();
  }

  function setValue(next) {
    current = next;
    if (groups) {
      const cur = opts.find((o) => o.value === current);
      if (cur) {
        const g = groups.find((gr) => gr.options.some((o) => o.value === cur.value));
        if (g) expandedProviders.add(g.value);
      }
    }
    paint();
  }

  function markActive(i) {
    index = i;
    $$('.dd-item', menu).forEach((el, n) => el.classList.toggle('active', n === i));
  }

  function openMenu() {
    if (!opts.length || trigger.disabled) return;
    open = true;
    fitMenu();
    menu.hidden = false;
    menu.style.transform = '';
    // 右对齐的下拉在窄屏会顶出左边（模型菜单 330 宽，触发器靠右）；
    // 打开后量一次，越界就整体平移回来。
    const mr = menu.getBoundingClientRect();
    const vw = document.documentElement.clientWidth || window.innerWidth;
    let shift = 0;
    if (mr.left < 8) shift = 8 - mr.left;
    else if (mr.right > vw - 8) shift = (vw - 8) - mr.right;
    if (shift) menu.style.transform = `translateX(${Math.round(shift)}px)`;
    host.classList.add('open');
    trigger.setAttribute('aria-expanded', 'true');
    const at = rows().findIndex((row) => row.kind === 'leaf' && row.opt.value === current);
    markActive(at < 0 ? 0 : at);
    const active = $('.dd-item.active', menu);
    if (active) active.scrollIntoView({ block: 'nearest' });
  }

  // 设置面板里的下拉在独立的滚动区内，按滚动区顶部算可用高度，
  // 否则会按视口高度算出一个被裁掉一截的长菜单。
  function fitMenu() {
    const boundary = host.closest('.settings-scroll');
    const boundaryTop = boundary ? boundary.getBoundingClientRect().top : 0;
    const space = trigger.getBoundingClientRect().top - boundaryTop - 24;
    const list = $('.dd-list', menu);
    if (list) list.style.maxHeight = `${Math.max(96, Math.min(space, 420))}px`;
  }

  function close() {
    if (!open) return;
    open = false;
    menu.hidden = true;
    menu.style.transform = '';
    host.classList.remove('open');
    trigger.setAttribute('aria-expanded', 'false');
    markActive(-1);
  }

  function choose(i) {
    const row = rows()[i];
    if (!row) return;
    if (row.kind === 'group') {
      // 一级只改变展开的 provider，不提交选择。
      if (!row.group.options.length) return;
      const p = row.group.value;
      if (expandedProviders.has(p)) expandedProviders.delete(p); else expandedProviders.add(p);
      paint();
      if (open) fitMenu();
      markActive(Math.min(i, rows().length - 1));
      return;
    }
    const opt = row.opt;
    if (opt?.disabled) return;
    close();
    trigger.focus();
    if (opt.action) {
      onSelect?.(opt.value, opt);
      return;
    }
    if (opt.value === current) return;
    current = opt.value;
    paint();
    onSelect?.(opt.value, opt);
  }

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    if (open) close(); else openMenu();
  });
  menu.addEventListener('click', (e) => {
    // 菜单内点击会重渲染行列表，原 target 脱离 DOM 后会被 document 的
    // 外部点击判定误当成「点在菜单外」而收起菜单；这里阻断冒泡。
    e.stopPropagation();
    const item = e.target.closest('.dd-item');
    if (item) choose(Number(item.dataset.i));
  });
  host.addEventListener('keydown', (e) => {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        openMenu();
      }
      return;
    }
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close();
      trigger.focus();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      markActive(Math.min(index + 1, rows().length - 1));
      $('.dd-item.active', menu)?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      markActive(Math.max(index - 1, 0));
      $('.dd-item.active', menu)?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      if (index >= 0) choose(index);
    } else if (e.key === 'Tab') {
      close();
    }
  });
  document.addEventListener('click', (e) => {
    if (open && !host.contains(e.target)) close();
  });

  function setDisabled(next) {
    trigger.disabled = !!next;
    host.classList.toggle('disabled', !!next);
    if (next) close();
  }

  setOptions(options, value);
  return {
    setOptions, setGroups, setValue, setDisabled, close,
    get value() { return current; },
    get label() { return currentOption()?.label || ''; },
    get options() { return opts.slice(); },
  };
}

/* 目录 = bootstrap 的模型表 + 线程带回的临时项；按完整三元组去重。 */
function modelCatalog() {
  const models = state.models.slice();
  const extra = state.sessionModel;
  if (extra && !models.some((m) => CdxModelPair.same(m, extra))) models.push(extra);
  return models;
}

function sourceLabelOf(source) {
  const hit = state.models.find((m) => (m.source || '') === (source || '') && m.sourceLabel);
  return hit?.sourceLabel || '';
}

/* 模型网关账号登录：发起设备码授权，轮询到完成后刷新模型菜单。 */
async function refreshModelCatalog() {
  const j = await api('/api/bootstrap');
  if (!j.ok) return;
  state.boot = j;
  state.models = j.models || [];
  buildModelSelect(j);
  buildEffortOptions();
}

async function startModelLogin(instance) {
  if (!instance) return;
  const res = await api(`/api/modelgw/instances/${encodeURIComponent(instance)}/login`, {});
  if (!res.ok) {
    toast(res.error?.message || '无法发起登录');
    return;
  }
  if (res.url) window.open(res.url, '_blank', 'noopener');
  toast('请在浏览器中完成授权，完成后模型菜单会自动刷新');
  pollModelLogin(instance);
}

async function pollModelLogin(instance) {
  for (let i = 0; i < 300; i++) {
    await new Promise((resolve) => setTimeout(resolve, 2000));
    const res = await api(`/api/modelgw/instances/${encodeURIComponent(instance)}/login`);
    if (!res.ok) return;
    if (res.status === 'authorized') {
      toast('已登录，模型菜单已刷新');
      await refreshModelCatalog();
      return;
    }
    if (res.status === 'failed' || res.status === 'expired' || res.status === 'canceled') {
      toast(res.error || '登录未完成，请重试');
      return;
    }
    if (res.status !== 'pending') return;
  }
}

/* state.modelChoice 是唯一的当前选择；LS 的 modelSelection 保存同一三元组。 */
function setModelChoice(choice) {
  const models = modelCatalog();
  const picked = choice?.model ? CdxModelPair.pairOf(choice) : null;
  if (picked && !models.some((m) => CdxModelPair.same(m, picked))) {
    models.push({
      source: picked.source,
      sourceLabel: sourceLabelOf(picked.source),
      provider: picked.provider,
      providerLabel: picked.provider || 'provider 未确认',
      value: picked.model,
      label: picked.model,
      description: picked.provider ? `provider：${picked.provider}` : 'provider 未确认',
    });
  }
  if (!models.length) {
    state.modelChoice = null;
    state.ddModel.setOptions([{ value: '', label: '跟随 config.toml' }], '');
    return;
  }
  if (picked) {
    state.modelChoice = picked;
  } else {
    const first = models[0];
    state.modelChoice = CdxModelPair.pairOf({
      source: first.source || '',
      provider: first.provider || '',
      model: first.value ?? first.model,
    });
  }
  LS.set('modelSelection', state.modelChoice);
  state.ddModel.setGroups(CdxModelPair.group(models, state.modelChoice), CdxModelPair.key(state.modelChoice));
}

function buildModelSelect(j) {
  const fallback = {
    source: j?.defaultSource || '',
    provider: j?.provider || '',
    model: j?.defaultModel || '',
  };
  const choice = CdxModelPair.migrate(
    LS.get('modelSelection', null), LS.get('model', ''), modelCatalog(), fallback,
  );
  setModelChoice(choice);
}

function currentModel() {
  return modelCatalog().find((m) => CdxModelPair.same(m, state.modelChoice)) || null;
}

/* provider 展示名：来源间同名 provider 用来源名消歧，返回「provider · source」；
   不重名时保持「显示名（provider ID）」的旧文案。 */
function providerDisplayName(provider, source = '') {
  const models = modelCatalog();
  const displayOf = (m) => m.providerLabel || m.provider || 'provider 未确认';
  const hit = models.find((m) => (m.provider || '') === provider && (m.source || '') === (source || ''))
    || models.find((m) => (m.provider || '') === provider);
  const label = hit ? displayOf(hit) : (provider || 'provider 未确认');
  const groups = new Set();
  for (const m of models) {
    if (displayOf(m) === label) groups.add(JSON.stringify([m.source || '', m.provider || '']));
  }
  if (groups.size > 1 && source) {
    return `${label} · ${hit?.sourceLabel || source}`;
  }
  return label !== provider ? `${label}（${provider}）` : label;
}

const EFFORT_LABELS = { low: '低', medium: '中', high: '高', xhigh: '极高', max: '最大', ultra: '超强' };

function buildEffortOptions() {
  const model = currentModel();
  const allowed = model?.efforts?.length ? model.efforts : ['low', 'medium', 'high', 'xhigh'];
  const wanted = LS.get('effort', '');
  const fallback = model?.defaultEffort && allowed.includes(model.defaultEffort) ? model.defaultEffort : '';
  state.ddEffort.setOptions(
    [{ value: '', label: '默认', desc: '使用模型的默认推理强度' }]
      .concat(allowed.map((e) => ({ value: e, label: EFFORT_LABELS[e] || e, desc: `推理强度：${e}` }))),
    allowed.includes(wanted) ? wanted : fallback,
  );
}

/* --------------------------------------------------------------- permission */

let pendingPerm = null;
// 最近一次真正生效的权限；完全权限风险弹窗取消时回退到这里。
let appliedPermission = DEFAULT_PERMISSION;

function buildPermissionOptions() {
  const value = defaultPermissionOf(state.settings);
  state.ddPerm.setOptions(PERMISSION_PRESETS.map((p) => ({
    value: p.value, label: p.label, desc: p.desc, danger: p.danger,
  })), value);
  appliedPermission = value;
}

function requestPermission(value) {
  if (value !== 'full-access') {
    applyPermission(value);
    return;
  }
  pendingPerm = value;
  $('#risk').hidden = false;
  $('#risk-ack').checked = false;
  $('#risk-ok').disabled = true;
  // 聚焦容器而不是复选框：Safari 会把脚本聚焦当成 :focus-visible，
  // 在复选框外画一圈 Chrome 没有的焦点框。
  setTimeout(() => $('#risk').focus(), 40);
}

function closeRisk() {
  $('#risk').hidden = true;
  pendingPerm = null;
}

function applyPermission(value) {
  appliedPermission = value;
  renderBanner();
  autoApprovePending();
  const preset = permissionPreset(value);
  if (value !== DEFAULT_PERMISSION) toast(`权限：${preset.label}`, 3200);
}

/* 展示用路径：/Users/<name>、/home/<name> 折叠成 ~；不要用于实际文件操作。 */
function prettyPath(p) {
  return String(p || '').replace(/^\/(?:Users|home)\/[^/]+/, '~');
}

function paintAuthBadge() {
  const el = $('#key-status');
  const b = state.boot || {};
  const account = b.account;
  // 成功状态是噪音：API key 正常时不占底栏，只有出问题才显示。
  if (account?.type === 'chatgpt') {
    el.hidden = false;
    el.textContent = `已登录 · ${account.email || account.planType || 'ChatGPT'}`;
    el.className = 'badge ok';
    el.title = [account.planType && `套餐 ${account.planType}`, account.workspaceName].filter(Boolean).join(' · ');
  } else if (account?.type === 'apiKey' || b.keyPresent) {
    el.hidden = true;
    el.textContent = '';
    el.className = 'badge';
    el.title = b.provider ? `provider: ${b.provider}` : '';
  } else if (b.requiresOpenaiAuth) {
    el.hidden = false;
    el.textContent = '未登录';
    el.className = 'badge bad';
    el.title = '在终端运行 codex login，或在 shell 里 export CODEX_API_KEY 后重启';
  } else {
    el.hidden = false;
    el.textContent = '登录状态未知';
    el.className = 'badge';
  }
}

function paintRate() {
  const el = $('#rate-status');
  const rl = state.rateLimits;
  if (!rl || !rl.primary) { el.hidden = true; return; }
  const used = Number(rl.primary.usedPercent);
  const left = Math.max(0, 100 - (Number.isFinite(used) ? used : 0));
  el.hidden = false;
  el.textContent = `配额 ${Math.round(left)}%`;
  el.className = 'badge ' + (left < 10 ? 'bad' : left < 30 ? 'warn' : 'ok');
  const reset = rl.primary.resetsAt ? new Date(rl.primary.resetsAt * 1000).toLocaleString() : '';
  el.title = [rl.planType && `套餐 ${rl.planType}`, reset && `重置 ${reset}`, rl.primary.windowDurationMins && `${rl.primary.windowDurationMins} 分钟窗口`].filter(Boolean).join(' · ');
}

function paintUsage() {
  const el = $('#usage-pill');
  if (!el) return;
  if (!state.usage) { el.hidden = true; return; }
  const u = state.usage;
  const total = u.total?.totalTokens;
  const win = u.modelContextWindow;
  el.hidden = false;
  el.textContent = win ? `${fmtNum(total)} / ${fmtNum(win)}` : fmtNum(total);
  const t = u.total || {};
  el.title = [
    `累计 ${t.totalTokens ?? 0} tokens`,
    `输入 ${t.inputTokens ?? 0}（缓存 ${t.cachedInputTokens ?? 0}）`,
    `输出 ${t.outputTokens ?? 0}`,
    t.reasoningOutputTokens ? `推理 ${t.reasoningOutputTokens}` : '',
    win ? `上下文窗口 ${win}` : '',
  ].filter(Boolean).join('\n');
}

/* -------------------------------------------- 上下文占比与缓存命中 */

function contextStat() {
  const u = state.usage;
  if (!u || !u.modelContextWindow) return null;
  const last = u.last || {};
  // 上下文窗口占用看的是本轮请求的输入；output 是生成结果，下一轮才会进入输入。
  const used = Number(last.inputTokens || last.totalTokens || 0);
  if (!used) return null;
  const pct = Math.max(0, Math.min(100, (used / u.modelContextWindow) * 100));
  return { used, win: u.modelContextWindow, pct };
}

function cacheHitOf(inputRaw, cachedRaw, extra = {}) {
  const input = Math.max(0, Number(inputRaw || 0));
  const cached = Math.min(input, Math.max(0, Number(cachedRaw || 0)));
  if (!input) return null;
  const pct = Math.max(0, Math.min(100, (cached / input) * 100));
  // 99.x% 不四舍五入成 100%；只有两者相等才显示真正的 100%。
  const shown = cached >= input ? 100 : Math.min(99.9, pct);
  const label = shown >= 99 ? `${shown.toFixed(1)}%` : `${Math.round(shown)}%`;
  return { pct, label, cached, input, ...extra };
}

function cacheHitStat() {
  const turn = currentTurnUsage();
  if (turn && Number(turn.input || 0) > 0) {
    return cacheHitOf(turn.input, turn.cached, { turn: true, active: !!turn.active });
  }
  const last = state.usage?.last;
  if (!last) return null;
  return cacheHitOf(last.inputTokens, last.cachedInputTokens, { turn: false, active: !!state.running });
}

function costPricingData() {
  return state.costPricing || state.boot?.pricing || null;
}

function fmtConfigValue(v, unit) {
  if (v == null || v === '') return '未设置';
  if (typeof v === 'number') return fmtNum(v) + (unit ? ' ' + unit : '');
  return String(v);
}

function costGuardOn() {
  return LS.get('cost-guard', true) !== false;
}

function warnCacheBreak(msg) {
  if (!costGuardOn()) return;
  const total = Number(state.usage?.total?.totalTokens || 0);
  if (total <= 0) return;
  toast(msg, 5600);
}

function beginTurnUsage() {
  if (state.turnUsage?.active && state.turnUsage.threadId === state.threadId) return;
  const total = state.usage?.total || {};
  state.turnUsage = {
    threadId: state.threadId,
    baseInput: Number(total.inputTokens || 0),
    baseCached: Number(total.cachedInputTokens || 0),
    baseOutput: Number(total.outputTokens || 0),
    input: 0,
    cached: 0,
    output: 0,
    active: true,
  };
}

function updateTurnUsage() {
  if (!state.turnUsage?.active) return;
  const total = state.usage?.total || {};
  state.turnUsage.input = Math.max(0, Number(total.inputTokens || 0) - Number(state.turnUsage.baseInput || 0));
  state.turnUsage.output = Math.max(0, Number(total.outputTokens || 0) - Number(state.turnUsage.baseOutput || 0));
  state.turnUsage.cached = Math.min(
    state.turnUsage.input,
    Math.max(0, Number(total.cachedInputTokens || 0) - Number(state.turnUsage.baseCached || 0)),
  );
}

function finishTurnUsage() {
  if (!state.turnUsage?.active) return;
  state.turnUsage.active = false;
  if (state.threadId && (state.turnUsage.input > 0 || state.turnUsage.output > 0)) {
    LS.set('turnusage:' + state.threadId, {
      input: state.turnUsage.input,
      cached: state.turnUsage.cached,
      output: state.turnUsage.output,
      at: Date.now(),
    });
  }
}

function loadTurnUsage(id) {
  const saved = id ? LS.get('turnusage:' + id, null) : null;
  state.turnUsage = saved ? { ...saved, threadId: id, active: false } : null;
}

function currentTurnUsage() {
  if (state.turnUsage?.active && state.turnUsage.threadId === state.threadId) return state.turnUsage;
  if (state.threadId) {
    const saved = LS.get('turnusage:' + state.threadId, null);
    if (saved) return saved;
  }
  return null;
}

function paintStats() {
  paintTeamStat();
  const host = $('#stat-usage');
  if (!host) return;
  const hit = cacheHitStat();
  const ctx = contextStat();
  const choices = usageChoices({
    tokens: Number(state.usage?.total?.totalTokens || 0),
    hit: hit ? {
      label: hit.label,
      input: hit.input,
      cached: hit.cached,
      scope: hit.active ? '本轮' : hit.turn ? '上轮' : '本次请求',
    } : null,
    ctx,
  });
  // 环形进度由 iconFor 回调读取，先写进 state 再 setOptions 触发重绘。
  state.usageCtxPct = ctx ? ctx.pct : 0;
  const pick = resolveStatPick(LS.get('statPick', '') || 'ctx', choices);
  const available = choices.filter((c) => c.available);
  host.hidden = !pick;
  state.ddUsage?.setOptions(available, pick);
  // 只有一项可用时没有可切的东西，触发器禁用（仍在 Tab 之外）。
  state.ddUsage?.setDisabled(available.length < 2);
  const cur = choices.find((c) => c.value === pick);
  host.classList.toggle('warn', cur?.tone === 'warn');
  host.classList.toggle('bad', cur?.tone === 'bad');
  updateMetaRow();
}

/* ------------------------------------------------------------------ SSE */

function applySseFrame(data) {
  state.lastSseAt = Date.now();
  let ev;
  try { ev = JSON.parse(data); } catch { return; }
  handleEvent(ev);
}

let threadResumePromise = null;

// codex app-server 重启后，thread/list 还能列出旧会话，但当前会话并没有被
// 加载进新进程；此时直接 turn/start 会报 "thread not found"。这里静默 resume
// 一次，让页面在 SSE 自动重连后不发刷新也能继续发消息。
function ensureThreadLoaded() {
  const tid = state.threadId;
  if (!tid) return Promise.resolve();
  if (threadResumePromise) return threadResumePromise;
  threadResumePromise = rpc('thread/resume', { threadId: tid })
    .catch(() => {})
    .finally(() => { threadResumePromise = null; });
  return threadResumePromise;
}

function onStreamUp() {
  const wasDown = !state.connected;
  touchSse();
  state.connected = true;
  state.streamUp = true;
  stopProbe();
  paintConn(true);
  maybeFinishBoot();
  if (wasDown) {
    if (state.threadNeedsResume) { state.threadNeedsResume = false; ensureThreadLoaded(); }
    refreshPending().catch(() => {});
    syncActiveThread({ merge: true }).catch(() => {});
    loadThreads({ reset: true }).catch(() => {});
    refreshBootstrap().catch(() => {});
  }
}

let probeTimer = null;
let probeAttempts = 0;

function stopProbe() {
  if (probeTimer) { clearInterval(probeTimer); probeTimer = null; }
  probeAttempts = 0;
}

function startProbe() {
  if (probeTimer) return;
  probeAttempts = 0;
  probeTimer = setInterval(async () => {
    if (state.connected || state.fatal) { stopProbe(); return; }
    probeAttempts += 1;
    try {
      const r = await fetch(withBase('/api/health'), { credentials: 'same-origin' });
      if (r.status === 401) {
        showFatal('服务端已重启，旧的访问令牌已失效。请用终端里新打印的完整网址重新打开。');
        stopProbe();
        return;
      }
      if (r.ok) {
        // 服务已经回来了：催 SharedWorker 立刻重开 SSE，而不是等浏览器退避。
        if (sharedSse) sharedSse.port.postMessage({ type: 'ping' });
        else if (state.sse && state.sse.readyState === 2) connectSSE();
        paintConn(false, '服务已恢复，正在连接…');
      }
    } catch { /* server still down */ }
  }, 3000);
}

function onStreamDown() {
  state.connected = false;
  state.streamUp = false;
  paintConn(false);
  startProbe();
}

let sharedSse = null;
let sharedSseBroken = false;
let sseWatchdog = 0;

function touchSse() { state.lastSseAt = Date.now(); }

function pokeSse() {
  if (sharedSse) {
    try { sharedSse.port.postMessage({ type: 'ping' }); } catch { /* handled by watchdog */ }
    return;
  }
  if (state.sse) {
    if (state.sse.readyState === 2) connectSSE();
    return;
  }
  if (!state.fatal) connectSSE();
}

function dropSharedSse() {
  sharedSseBroken = true;
  try { sharedSse?.port.close(); } catch { /* ignore */ }
  sharedSse = null;
}

function connectSSE(force = false) {
  if (state.sse) { try { state.sse.close(); } catch { /* ignore */ } state.sse = null; }
  if (force && sharedSse) {
    // A page restored from Safari's back/forward cache may hold a worker port
    // that was frozen while the page was away. Start from a clean connection.
    try { sharedSse.port.close(); } catch { /* ignore */ }
    sharedSse = null;
    sharedSseBroken = false;
  }

  // One SharedWorker-owned EventSource per origin, so opening many tabs cannot
  // exhaust Chrome's six-connection-per-origin limit.
  if (!sharedSseBroken && typeof SharedWorker === 'function') {
    try {
      if (!sharedSse) {
        sharedSse = new SharedWorker(withBase('/sse-worker.js'), { name: 'codex-web-sse' });
        sharedSse.port.onmessage = (e) => {
          const m = e.data || {};
          touchSse();
          if (m.type === '__conn') { if (m.ok) onStreamUp(); else onStreamDown(); return; }
          if (m.type === '__ping') return;
          if (m.type === '__raw') applySseFrame(m.data);
        };
        sharedSse.onerror = () => {
          dropSharedSse();
          connectSSE();
        };
      }
      sharedSse.port.start();
      sharedSse.port.postMessage({ type: 'ping' });
      startSseWatchdog();
      return;
    } catch {
      dropSharedSse();
    }
  }

  const es = new EventSource(withBase('/api/events'));
  state.sse = es;
  es.onopen = onStreamUp;
  es.onerror = () => {
    onStreamDown();
    if (es.readyState === 2) { try { es.close(); } catch { /* ignore */ } setTimeout(() => connectSSE(), 3000); }
  };
  es.onmessage = (e) => applySseFrame(e.data);
  startSseWatchdog();
}

// Safari may suspend a SharedWorker, and background pages can be frozen, without
// closing their EventSource. No event arrives but the badge still says "已连接".
// Ping the worker; if it stops answering, rebuild on a page-owned EventSource.
function startSseWatchdog() {
  if (sseWatchdog) return;
  sseWatchdog = setInterval(() => {
    if (document.hidden || state.fatal) return;
    if (Date.now() - (state.lastSseAt || 0) < 40000) return;
    if (sharedSse) {
      const before = state.lastSseAt;
      pokeSse();
      setTimeout(() => {
        if (document.hidden || state.fatal) return;
        if (state.lastSseAt === before) {
          dropSharedSse();
          connectSSE();
        }
      }, 4000);
      return;
    }
    if (!state.sse || state.sse.readyState === 2) connectSSE();
  }, 15000);
}

let lastConnPaint = { ok: true, note: '' };
function paintConn(ok, note = '') {
  lastConnPaint = { ok, note };
  if (paintSuspended()) { state.uiDirty = true; return; }
  const b = $('#conn-status');
  b.textContent = ok ? '已连接' : (note || '重连中…');
  b.className = 'badge ' + (ok ? 'ok' : 'bad');
  renderBanner();
}

function handleEvent(ev) {
  if (ev.type === 'hello') {
    if (ev.pending) {
      state.pending.clear();
      for (const r of ev.pending) addPending(r);
      autoApprovePending();
      paintApprovals();
    }
    return;
  }
  if (ev.type === 'notification') {
    if (ev.method === 'skills/changed') {
      skillPop.loadedAt = 0; skillPop.cwd = ''; skillPop.skills = [];
      if (skillPop.open) updateSkillPop();
    }
    return onNotification(ev.method, ev.params || {}, ev.threadId || null);
  }
  if (ev.type === 'request') {
    const entry = addPending(ev);
    if (!autoApproveEntry(entry)) paintApprovals();
    return;
  }
  if (ev.type === 'request/resolved') {
    state.pending.delete(String(ev.id));
    paintApprovals();
    return;
  }
  if (ev.type === 'server') {
    if (ev.event === 'exit') {
      state.running = false;
      state.awaiting = false;
      state.pending.clear();
      scheduleActivityLayout();
      paintApprovals();
      updateStatus();
      toast('codex app-server 退出了，正在自动重启…', 7000);
      renderBanner();
    } else if (ev.event === 'error') {
      toast(ev.message || 'codex 启动失败', 8000);
    } else if (ev.event === 'ready') {
      toast('codex app-server 已就绪', 2500);
      ensureThreadLoaded();
      refreshBootstrap().catch(() => {});
    } else if (ev.event === 'log') {
      if (/error|错误|failed/i.test(ev.line || '')) console.warn('[codex]', ev.line);
    }
  }
}

function onNotification(method, p, tid) {
  // 新对话的 threadId 为空时，绝不能把其它会话的事件当成当前会话。
  const current = !!tid && tid === state.threadId;
  switch (method) {
    case 'thread/started': {
      const t = p.thread || {};
      if (t.id) {
        if (t.id === state.threadId && !t.cwd && state.cwd) t.cwd = state.cwd;
        upsertThread(t);
        // thread/started 的通知不带 threadId；只更新已经由 thread/start
        // 响应绑定好的当前会话，不抢占其它标签页/工作区新开的线程。
        if (t.id === state.threadId) {
          state.title = t.name || state.title;
          paintHeader();
        }
        schedulePaintWorkspaces();
      }
      break;
    }
    case 'thread/name/updated': {
      const t = state.threads.find((x) => x.id === p.threadId);
      if (t) t.name = p.threadName;
      if (p.threadId === state.threadId) { state.title = p.threadName || state.title; paintHeader(); }
      schedulePaintWorkspaces();
      break;
    }
    case 'thread/status/changed': {
      const st = p.status || {};
      const meta = metaOf(p.threadId);
      if (st.type === 'active') {
        meta.running = true;
        meta.awaiting = (st.activeFlags || []).some((f) => f === 'waitingOnApproval' || f === 'waitingOnUserInput');
        if (current) {
          if (!state.running) state.turnStartedAt = Date.now();
          state.running = true;
          state.awaiting = meta.awaiting;
          scheduleActivityLayout();
        }
      } else if (st.type === 'idle' || st.type === 'systemError' || st.type === 'notLoaded') {
        meta.running = false;
        meta.awaiting = false;
        if (current) { state.running = false; state.awaiting = false; scheduleActivityLayout(); }
      }
      if (current) updateStatus();
      schedulePaintWorkspaces();
      break;
    }
    case 'turn/started': {
      const meta = metaOf(p.threadId);
      meta.running = true;
      meta.unread = false;
      state.readQueue = removeRead(state.readQueue, p.threadId);
      if (current) {
        state.turnId = p.turn?.id || state.turnId;
        state.running = true;
        state.turnStartedAt = Date.now();
        scheduleActivityLayout();
        const prepared = pendingArtifactBaseline;
        pendingArtifactBaseline = null;
        startArtifactTurn(state.turnId, prepared?.threadId === state.threadId ? prepared.baseline : null);
        beginTurnUsage();
        paintStats();
        updateStatus();
        paintQueue();
      }
      schedulePaintWorkspaces();
      break;
    }
    case 'turn/completed': {
      const t = p.turn || {};
      const meta = metaOf(p.threadId);
      meta.running = false;
      meta.awaiting = false;
      if (current) {
        for (const item of t.items || []) upsertItem(item, { final: true, turnId: t.id });
        state.running = false;
        state.turnId = null;
        state.awaiting = false;
        scheduleActivityLayout();
        finishTurnUsage();
        finishArtifactTurn(t.id).catch(() => {});
        broadcast({ type: 'idle', threadId: p.threadId });
        if (t.status === 'failed') addSystemError(t.error?.message || '本回合失败');
        state.readQueue = enqueueRead(state.readQueue, p.threadId, attentionReadLimitOf(state.settings));
        refreshBranch();
        scheduleFilesRefresh();
        updateStatus();
        maybeSendQueued();
      } else {
        meta.unread = true;
      }
      if (document.hidden || !current) {
        markDoneUnread(p.threadId);
        maybeNotifyCompletion(p.threadId, t);
      }
      schedulePaintWorkspaces();
      loadThreads({ reset: true }).catch(() => {});
      updateTitle();
      break;
    }
    case 'item/started':
      if (current) {
        upsertItem({ ...p.item, startedAtMs: p.item?.startedAtMs ?? p.startedAtMs }, { final: false, turnId: p.turnId });
      }
      break;
    case 'item/completed':
      if (current) {
        upsertItem(p.item, { final: true, turnId: p.turnId });
        if (['commandExecution', 'mcpToolCall', 'dynamicToolCall'].includes(p.item?.type)) {
          scheduleArtifactGitRefresh();
        }
      }
      break;
    case 'item/agentMessage/delta':
      if (current) {
        applyDelta(p.itemId, 'text', p.delta, 'agentMessage');
      }
      break;
    case 'item/reasoning/summaryTextDelta':
      if (current) applyDelta(p.itemId, 'summaryText', p.delta, 'reasoning');
      break;
    case 'item/reasoning/textDelta':
      if (current) applyDelta(p.itemId, 'contentText', p.delta, 'reasoning');
      break;
    case 'item/reasoning/summaryPartAdded':
      // 摘要分段：补一个分隔，避免多段标题被无间隔拼接。
      if (current) applyDelta(p.itemId, 'summaryText', '\n\n', 'reasoning');
      break;
    case 'item/commandExecution/outputDelta':
      if (current) applyDelta(p.itemId, 'aggregatedOutput', p.delta, 'commandExecution', true);
      break;
    case 'item/plan/delta':
      if (current) applyDelta(p.itemId, 'text', p.delta, 'plan');
      break;
    case 'item/fileChange/patchUpdated': {
      if (!current) break;
      const it = state.items.get(p.itemId);
      if (it) { it.changes = p.changes || it.changes; paintItem(it, true); }
      break;
    }
    case 'serverRequest/resolved': {
      state.pending.delete(String(p.requestId));
      paintApprovals();
      break;
    }
    case 'thread/tokenUsage/updated': {
      if (current) {
        state.usage = p.tokenUsage;
        updateTurnUsage();
        paintUsage();
        if (state.threadId) {
          try { LS.set('usage:' + state.threadId, p.tokenUsage); } catch { /* 配额满时忽略 */ }
        }
        paintStats();
      }
      break;
    }
    case 'account/rateLimits/updated': {
      state.rateLimits = p.rateLimits;
      paintRate();
      break;
    }
    case 'thread/compacted':
    case 'context/compacted': {
      if (current) {
        syncActiveThread().catch(() => {});
        // 压缩完成后通常紧跟着一个带耗时的 contextCompaction item，优先用它提示；
        // 等一会儿没等到 item 再退回纯文字提示，避免两条重复。
        if (state.compactFallback) clearTimeout(state.compactFallback);
        const compactTid = tid;
        state.compactFallback = setTimeout(() => {
          state.compactFallback = 0;
          if (state.threadId !== compactTid) return;
          addSystemNote('上下文已压缩');
        }, 2500);
      }
      break;
    }
    case 'thread/archived':
    case 'thread/unarchived': {
      const id = p.threadId;
      state.threads = state.threads.filter((t) => t.id !== id);
      if (id === state.threadId && method === 'thread/archived') newThread();
      schedulePaintWorkspaces();
      break;
    }
    case 'thread/deleted': {
      const id = p.threadId;
      LS.del(artStorageKey(id));
      state.threads = state.threads.filter((t) => t.id !== id);
      if (id === state.threadId) newThread();
      schedulePaintWorkspaces();
      break;
    }
    case 'error': {
      const msg = p.error?.message || '发生错误';
      if (p.willRetry) {
        toast(`模型连接中断，正在重试… ${msg}`, 6000);
      } else if (current && !/Reconnecting|stream disconnected/i.test(msg)) {
        addSystemError(msg);
      }
      break;
    }
    case 'warning':
    case 'configWarning': {
      toast(p.message || p.warning || '配置警告', 7000);
      break;
    }
    default:
      break;
  }
}

function metaOf(id) {
  if (!id) id = state.threadId || 'new';
  if (!state.threadMeta[id]) state.threadMeta[id] = { running: false, awaiting: false, unread: false };
  return state.threadMeta[id];
}

async function refreshPending() {
  const j = await api('/api/pending');
  if (!j.ok) return;
  state.pending.clear();
  for (const r of j.pending || []) addPending(r);
  autoApprovePending();
  paintApprovals();
}

async function refreshBootstrap() {
  const j = await api('/api/bootstrap');
  if (!j.ok) return;
  state.boot = { ...state.boot, ...j };
  if (Array.isArray(j.models) && j.models.length) {
    state.models = j.models;
    buildModelSelect(state.boot);
    buildEffortOptions();
  }
  state.rateLimits = j.rateLimits || state.rateLimits;
  state.workspaces = j.workspaces?.workspaces || state.workspaces;
  state.hidden = j.workspaces?.hidden || state.hidden;
  paintAuthBadge();
  paintRate();
  schedulePaintWorkspaces();
  renderBanner();
}

let syncSeq = 0;
let syncInFlight = null;

async function syncActiveThread({ merge = false, force = false } = {}) {
  const tid = state.threadId;
  if (!tid || state.switchingTo) return;
  if (syncInFlight && syncInFlight.tid === tid) return syncInFlight.promise;
  const now = Date.now();
  if (!force && now - (state.lastSyncAt || 0) < 1200) return;
  state.lastSyncAt = now;
  const seq = ++syncSeq;
  const run = (async () => {
    const res = await rpc('thread/read', { threadId: tid });
    if (state.threadId !== tid || seq !== syncSeq) return;
    const thread = res.thread || {};
    if (!thread.id) return;
    let page = null;
    // 已释放较新一端时只更新元数据：合并最新页会替换用户正在看的旧窗口。
    if (!state.historyTailTrimmed) {
      try {
        page = await rpc('thread/turns/list', turnsPageParams(tid, null, HISTORY_PAGE_TURNS));
      } catch { /* metadata is still useful when history cannot be read */ }
    }
    if (state.threadId !== tid || seq !== syncSeq) return;
    if (page) {
      const latest = pageTurnsAsc(page);
      if (latest.length) {
        const merged = mergeLatestTurns(state.historyTurns, latest);
        if (merged.resetWindow) {
          state.historyCursor = page?.nextCursor || null;
          if (merged.turns.length) rebuildFromThread({ turns: merged.turns }, { progressive: true, preserveScroll: merge });
        } else {
          // 只处理最新一页；更早的已加载页与游标保持不动。
          mergeFromThread({ turns: merged.turns }, { onlyTurns: latest });
        }
      }
    }
    state.title = thread.name || thread.preview || state.title;
    const st = thread.status || {};
    state.running = st.type === 'active';
    state.awaiting = (st.activeFlags || []).includes('waitingOnApproval') || (st.activeFlags || []).includes('waitingOnUserInput');
    const turns = state.historyTurns || [];
    const active = [...turns].reverse().find((t) => t.status === 'inProgress');
    state.turnId = active ? active.id : null;
    paintHeader();
    updateStatus();
    // A recovery sync must not yank a reader back to the bottom.
    if (merge) scrollToBottom();
    else scrollToBottom(true);
  })();
  syncInFlight = { tid, promise: run };
  try {
    await run;
  } finally {
    if (syncInFlight && syncInFlight.promise === run) syncInFlight = null;
  }
}

/* ------------------------------------------------------------------ threads */

function mergeThread(prev, next) {
  return mergeThreadRecord(prev, next);
}

function upsertThread(t) {
  if (!t || !t.id) return;
  const i = state.threads.findIndex((x) => x.id === t.id);
  if (i >= 0) state.threads[i] = mergeThread(state.threads[i], t);
  else state.threads.unshift(t);
}

let loadSeq = 0;
async function loadThreads({ reset = false } = {}) {
  const seq = ++loadSeq;
  const qs = new URLSearchParams({ limit: '50' });
  if (state.search) qs.set('search', state.search);
  if (state.archivedView) qs.set('archived', '1');
  if (!reset && state.nextCursor) qs.set('cursor', state.nextCursor);
  const j = await api('/api/threads?' + qs.toString());
  if (seq !== loadSeq) return false;
  if (!j.ok) {
    toast(j.error?.message || '加载会话失败');
    return false;
  }
  const keep = reset
    ? state.threads.filter((t) => t.id === state.threadId || state.threadMeta[t.id]?.running)
    : state.threads;
  // 先放当前记录，再合并服务端记录：列表提供完整字段，本地保留尚未落盘的
  // 新会话和较新的临时活动时间。显示顺序由当前排序器决定。
  state.threads = normalizeThreads([...keep, ...(j.data || [])]);
  state.nextCursor = j.nextCursor || null;
  state.readStates = j.readStates || state.readStates || {};
  schedulePaintWorkspaces();
  return true;
}

let moreLoading = false;

// 左侧列表滚到底自动加载下一页；全部树收起时没有会话列表可滚，不触发。
function maybeLoadMoreThreads() {
  if (moreLoading || !state.nextCursor) return;
  if (!hasExpandedWorkspace(wsTree, wsExpanded)) return;
  const box = $('#ws-tree');
  if (!box) return;
  if (box.scrollHeight - box.scrollTop - box.clientHeight > 120) return;
  moreLoading = true;
  const cursor = state.nextCursor;
  loadThreads().then((ok) => {
    moreLoading = false;
    if (ok && state.nextCursor && state.nextCursor !== cursor) requestAnimationFrame(maybeLoadMoreThreads);
  }, () => { moreLoading = false; });
}

function baseName(p) {
  if (!p) return '未命名';
  const s = String(p).replace(/\\/g, '/');
  if (s === '/') return '/';
  const parts = s.replace(/\/+$/, '').split('/');
  return parts[parts.length - 1] || p;
}

function localImageUrl(raw) {
  let p = String(raw || '').trim();
  if (/^file:\/\//i.test(p)) {
    try {
      const u = new URL(p);
      p = decodeURIComponent(u.pathname || '');
      if (u.host && u.host !== 'localhost') p = '//' + u.host + p;
      if (/^\/[A-Za-z]:\//.test(p)) p = p.slice(1);
    } catch {
      p = p.replace(/^file:\/\//i, '');
    }
  }
  return withBase('/api/image?path=' + encodeURIComponent(p));
}

function workspaceExists(p) {
  const w = state.workspaces.find((x) => x.path === p);
  return w ? w.exists !== false : true;
}

function threadGroups() {
  const savedList = state.workspaces || [];
  const saved = savedList.map((w) => w.path);
  const savedByPath = new Map(savedList.map((w) => [w.path, w]));
  const hidden = new Set(state.hidden || []);
  const seen = new Set();
  const paths = [];
  const ignoreHidden = Boolean(state.search) || state.archivedView;
  const add = (p) => {
    if (!p || seen.has(p) || (!ignoreHidden && hidden.has(p))) return;
    seen.add(p);
    paths.push(p);
  };
  for (const p of saved) add(p);
  add(state.cwd);
  const byTime = [...state.threads].sort((a, b) => (b.updatedAt || 0) - (a.updatedAt || 0));
  for (const t of byTime) add(t.cwd);

  return paths.map((p) => {
    const candidates = state.threads.filter((t) => (t.cwd || '') === p);
    const view = workspaceThreadView(candidates, {
      limit: state.sessionLimit,
      sort: state.sort,
      currentId: state.threadId,
      labelOf: threadLabel,
    });
    return {
      path: p,
      pinned: savedByPath.get(p)?.pinned === true,
      exists: workspaceExists(p),
      threads: view.threads,
      total: view.total,
      candidateTotal: view.total,
      allThreads: orderThreads(candidates, state.sort, threadLabel),
    };
  });
}

function threadLabel(t) {
  return t.name || (t.preview || '').slice(0, 80) || '未命名会话';
}

function userTextOf(item) {
  return (item?.content || []).filter((c) => c.type === 'text').map((c) => c.text).join('\n');
}

// 标题取最新一轮提问的第一行，纯本地截取，不额外调用模型、不花 token。
function titleFromQuestion(text) {
  const line = String(text || '')
    .replace(/```[\s\S]*?```/g, ' ')
    .split('\n')
    .map((s) => s.trim())
    .find(Boolean) || '';
  return line.replace(/\s+/g, ' ').slice(0, 40);
}

// 每轮把会话标题更新成这一轮的问题，并持久化到 app-server；
// 用户手动重命名过的会话保持原名。
function autoTitleThread(text, hasAttachments = false) {
  const id = state.threadId;
  if (!id || rebuilding) return;
  if (LS.get('renamed:' + id)) return;
  if (shouldKeepTitle({ text, enabled: keepTitleOnShortCommandEnabled(), hasAttachments })) return;
  const title = titleFromQuestion(text);
  if (!title || title === state.title) return;
  state.title = title;
  const t = state.threads.find((x) => x.id === id);
  if (t) t.name = title;
  paintHeader();
  schedulePaintWorkspaces();
  api('/api/threads/rename', { threadId: id, name: title }).catch(() => {});
}

let wsTree = [];

function wsExpanded(path) {
  return state.expanded[path] ?? (path === state.cwd || isAncestor(path, state.cwd));
}

function wsMenuItems(dir, removable = true, options = {}) {
  const items = dirMenuItems(dir, true, options);
  if (!removable) return items;
  return [
    ...items,
    { sep: true },
    { label: '从列表移除', danger: true, action: () => removeWorkspace(dir) },
  ];
}

function wsNodeOf(path, nodes = wsTree) {
  for (const node of nodes || []) {
    if (node.path === path) return node;
    const found = wsNodeOf(path, node.children);
    if (found) return found;
  }
  return null;
}

function paintSwitching() {
  const main = document.querySelector('.convo-main');
  if (main) main.classList.toggle('switching', !!state.switchingTo);
  const box = $('#messages');
  if (box) box.setAttribute('aria-busy', state.switchingTo ? 'true' : 'false');
  const activeId = state.switchingTo || state.threadId;
  document.querySelectorAll('.thread-item[data-id]').forEach((el) => {
    const id = el.dataset.id;
    el.classList.toggle('switching', !!state.switchingTo && id === state.switchingTo);
    el.classList.toggle('active', id === activeId);
  });
}

let wsPaintRaf = 0;
let wsRendered = { mode: '', search: '', keys: [], html: new Map() };

function schedulePaintWorkspaces() {
  if (wsPaintRaf) return;
  if (paintSuspended()) { state.uiDirty = true; return; }
  wsPaintRaf = requestAnimationFrame(() => {
    wsPaintRaf = 0;
    if (paintSuspended()) { state.uiDirty = true; return; }
    paintWorkspaces();
  });
}

function paintWorkspaces() {
  const box = $('#ws-tree');
  if (!box) return;
  if (state.viewMode === 'attention') {
    wsTree = [];
    wsRendered = { mode: 'attention', search: '', keys: [], html: new Map() };
    paintAttentionView(box);
    return;
  }
  const groups = threadGroups();
  if (!groups.length) {
    wsTree = [];
    wsRendered = { mode: state.viewMode, search: state.search || '', keys: [], html: new Map() };
    box.innerHTML = '<div class="ws-empty">还没有工作区，点右上角的目录图标添加</div>';
    return;
  }
  wsTree = state.viewMode === 'workspace'
    ? groups.map((g) => ({ ...g, children: [], total: g.threads.length }))
    : buildWorkspaceTree(groups);

  const rows = wsTree.map((node) => ({ key: rowKey(node), html: wsNodeHtml(node, 0) }));
  const keys = rows.map((r) => r.key);
  const searchSig = state.search || '';
  const full = wsRendered.mode !== state.viewMode || wsRendered.search !== searchSig
    || wsRendered.keys.length === 0 || box.querySelector(':scope > .ws-empty');
  if (full) {
    box.innerHTML = rows.map((r) => r.html).join('');
  } else {
    const diff = diffRows(wsRendered.keys, keys);
    for (const key of diff.removed) {
      const node = [...box.children].find((el) => el.dataset && el.dataset.path === key);
      if (node) node.remove();
    }
    for (const row of rows) {
      const node = [...box.children].find((el) => el.dataset && el.dataset.path === row.key);
      if (!node) { box.insertAdjacentHTML('beforeend', row.html); continue; }
      if (wsRendered.html.get(row.key) !== row.html) node.outerHTML = row.html;
    }
    // 只调整顺序，不重建内容没变的节点（保住展开态/滚动/焦点）。
    rows.forEach((row, i) => {
      const node = [...box.children].find((el) => el.dataset && el.dataset.path === row.key);
      if (!node) return;
      const at = box.children[i];
      if (at !== node) box.insertBefore(node, at || null);
    });
  }
  wsRendered = { mode: state.viewMode, search: searchSig, keys, html: new Map(rows.map((r) => [r.key, r.html])) };
  maybeLoadMoreThreads();
}

function attentionItemHtml(item) {
  const t = item.thread;
  const meta = state.threadMeta[t.id] || {};
  const unread = meta.unread && t.id !== state.threadId;
  const act = t.id === (state.switchingTo || state.threadId) ? ' active' : '';
  const switching = t.id === state.switchingTo ? ' switching' : '';
  const title = threadLabel(t);
  const ws = item.workspace
    ? `<span class="attention-ws" title="${esc(t.cwd || '')}">${esc(item.workspace)}</span>`
    : '';
  return `<div class="thread-item attention-item${act}${switching}${unread ? ' unread' : ''}" data-id="${esc(t.id)}" title="${esc(title)}">
      ${unread ? '<span class="unread-dot" title="AI 已完成，未查看" aria-label="AI 已完成，未查看"></span>' : ''}
      <span class="t attention-text">${ws}<span class="attention-title">${esc(title)}</span></span>
      ${meta.running ? '<span class="spin" title="运行中"></span>' : ''}
      <span class="when">${esc(relTime(t.updatedAt || t.createdAt))}</span>
      <button class="mini row-menu" data-act="thread-menu" data-id="${esc(t.id)}" aria-label="会话操作" aria-haspopup="menu">⋯</button>
    </div>`;
}

function paintAttentionView(box) {
  wsTree = [];
  const threads = threadGroups().flatMap((g) => g.allThreads);
  const groups = attentionGroups({
    threads,
    meta: state.threadMeta,
    currentId: state.threadId,
    readQueue: state.readQueue,
    limit: attentionReadLimitOf(state.settings),
  });
  if (!groups.length) {
    box.innerHTML = '<div class="ws-empty attention-empty">现在没有需要关注的会话</div>';
    return;
  }
  box.innerHTML = groups.map((g) => `<section class="attention-group" data-group="${esc(g.key)}">
      <div class="attention-head"><span class="attention-label">${esc(g.label)}</span><span class="attention-count">${g.items.length}</span></div>
      <div class="ws-threads attention-threads">${g.items.map(attentionItemHtml).join('')}</div>
    </section>`).join('');
}

function wsNodeHtml(node, depth) {
  const expanded = wsExpanded(node.path);
  const active = node.path === state.cwd ? ' active' : '';
  const missing = node.exists ? '' : ' missing';
  const synthetic = node.synthetic ? ' synthetic' : '';
  const savedRow = (state.workspaces || []).some((w) => w.path === node.path);
  const folder = node.synthetic
    ? `<span class="ws-folder" aria-hidden="true">${folderIcon(expanded)}</span>`
    : '';
  const pin = node.pinned
    ? `<span class="ws-pin" title="已置顶" aria-label="已置顶">${WS_PIN_SVG}</span>`
    : '';
  const count = workspaceSessionCount(node);
  const items = node.threads.map((t) => {
    const meta = state.threadMeta[t.id] || {};
    const unread = meta.unread && t.id !== state.threadId;
    const act = t.id === (state.switchingTo || state.threadId) ? ' active' : '';
    const switching = t.id === state.switchingTo ? ' switching' : '';
    const title = threadLabel(t);
    return `<div class="thread-item${act}${switching}${unread ? ' unread' : ''}" data-id="${esc(t.id)}" title="${esc(title)}">
        ${unread ? '<span class="unread-dot" title="AI 已完成，未查看" aria-label="AI 已完成，未查看"></span>' : ''}
        <span class="t">${esc(title)}</span>
        ${meta.running ? '<span class="spin" title="运行中"></span>' : ''}
        <span class="when">${esc(relTime(t.updatedAt || t.createdAt))}</span>
        <button class="mini row-menu" data-act="thread-menu" data-id="${esc(t.id)}" aria-label="会话操作" aria-haspopup="menu">⋯</button>
      </div>`;
  }).join('');
  const kids = node.children.map((child) => wsNodeHtml(child, depth + 1)).join('');
  const empty = items || (node.exists && node.children.length) ? '' : `<div class="ws-empty">${node.exists ? '还没有会话' : '目录不存在'}</div>`;
  const threadsHtml = items || empty ? `<div class="ws-threads">${items}${empty}</div>` : '';
  const body = expanded
    ? `${kids ? `<div class="ws-children">${kids}</div>` : ''}${threadsHtml}`
    : '';
  return `<div class="ws${expanded ? '' : ' collapsed'}${missing}${synthetic}${node.pinned ? ' pinned' : ''}" data-path="${esc(node.path)}" style="--depth:${depth}">
      <div class="ws-row${active}${node.pinned ? ' pinned' : ''}" data-path="${esc(node.path)}"${savedRow ? ' draggable="true"' : ''} aria-expanded="${expanded ? 'true' : 'false'}" title="${esc(node.path)}">
        <span class="ws-caret" data-act="toggle" data-path="${esc(node.path)}">›</span>
        ${folder}
        ${pin}
        <span class="ws-name">${esc(baseName(node.path))}</span>
        <span class="ws-meta"${count.title ? ` title="${esc(count.title)}"` : ''}>${esc(count.label)}</span>
        <span class="ws-acts">
          <button class="mini ws-menu-btn" data-act="ws-menu" data-path="${esc(node.path)}" title="工作区操作" aria-label="工作区操作" aria-haspopup="menu" aria-expanded="false">⋯</button>
          <button class="mini" data-act="new-in" data-path="${esc(node.path)}" title="在此目录新建会话" aria-label="在此目录新建会话">＋</button>
        </span>
      </div>
      ${body}
    </div>`;
}

function setCwd(p) {
  if (!p) return;
  const moved = p !== state.cwd;
  if (moved) {
    gitChanges.data = null;
    gitChanges.seq++;
    dropDiffTabs();
  }
  state.cwd = p;
  LS.set('cwd', p);
  if (moved) refreshBranch();
  paintHeader();
  if (fp.open) {
    if (!fp.tabs.length) fpSeedTabs();
    const tab = fpTabById(fp.active) || fp.tabs[0];
    if (tab) activateFpTab(tab.id, { persist: false });
  }
}

function toggleWorkspace(p) {
  const cur = wsExpanded(p);
  state.expanded[p] = !cur;
  LS.set('ws-expanded', state.expanded);
  schedulePaintWorkspaces();
}

function expandAncestors(p) {
  let cur = parentPath(wsTree, p);
  while (cur) {
    state.expanded[cur] = true;
    cur = parentPath(wsTree, cur);
  }
}

async function addWorkspace(p) {
  const j = await api('/api/workspaces', { op: 'add', path: p });
  if (!j.ok) {
    toast(j.error?.message || '添加失败');
    return false;
  }
  state.workspaces = j.workspaces || [];
  state.hidden = j.hidden || [];
  setCwd(j.path || p);
  state.expanded[state.cwd] = true;
  LS.set('ws-expanded', state.expanded);
  schedulePaintWorkspaces();
  paintBranch();
  return true;
}

async function removeWorkspace(p) {
  const j = await api('/api/workspaces', { op: 'remove', path: p });
  if (!j.ok) {
    toast(j.error?.message || '移除失败');
    return;
  }
  state.workspaces = j.workspaces || [];
  state.hidden = j.hidden || [];
  if (state.cwd === p) {
    const next = state.workspaces.map((w) => w.path).find((x) => x !== p) || state.boot?.home || '/';
    setCwd(next);
  }
  schedulePaintWorkspaces();
  paintBranch();
  toast('已从工作区移除，不会删除文件夹；会话仍在历史里');
}

function lastThreadFor(cwd) {
  const id = LS.get('last:' + cwd, '');
  return state.threads.find((t) => t.id === id) ? id : '';
}

/* ------------------------------------------------------------------ resume / new */

function applyResumeSettings(res, thread) {
  if (thread?.cwd) {
    setCwd(thread.cwd);
    state.expanded[thread.cwd] = true;
    expandAncestors(thread.cwd);
    LS.set('ws-expanded', state.expanded);
  } else if (res?.cwd) {
    setCwd(res.cwd);
  }
  // 加载线程时服务端返回的 provider 才是线程已确认的状态；加载不算显式选择。
  state.threadProvider = typeof res?.modelProvider === 'string' ? res.modelProvider : '';
  state.threadSource = '';
  state.modelExplicit = false;
  if (res?.model) {
    // 线程返回的 (provider, model) 是实际状态；缺 provider 时只标未确认，不从模型名推断。
    const provider = typeof res.modelProvider === 'string' ? res.modelProvider : '';
    // 来源只有从目录里唯一命中时才可确认；跨来源同名则保持未确认。
    const hits = (state.models || []).filter(
      (m) => (m.provider || '') === provider && (m.value ?? m.model) === res.model,
    );
    const source = hits.length === 1 ? (hits[0].source || '') : '';
    state.sessionModel = {
      source,
      sourceLabel: sourceLabelOf(source),
      provider,
      providerLabel: provider || 'provider 未确认',
      value: res.model,
      label: res.model,
      description: provider ? '来自该会话' : '来自该会话 · provider 未确认',
    };
    setModelChoice({ source, provider, model: res.model });
    state.threadSource = source;
  } else {
    // 空线程走 thread/read 兜底时没有模型信息：临时项属于上一个线程，清掉不残留。
    state.sessionModel = null;
    if (state.modelChoice && !state.models.some((m) => CdxModelPair.same(m, state.modelChoice))) {
      buildModelSelect(state.boot || {});
    }
  }
  const sandbox = typeof res?.sandbox === 'string' ? res.sandbox : res?.sandbox?.type;
  // Show the thread's own policy; switching modes persists on explicit pick.
  // Threads without a recorded policy fall back to the global new-session default.
  const preset = (sandbox || res?.approvalPolicy)
    ? presetFromPolicy(sandbox, res?.approvalPolicy)
    : defaultPermissionOf(state.settings);
  state.ddPerm.setValue(preset);
  appliedPermission = preset;
  buildEffortOptions();
  if (res?.reasoningEffort) state.ddEffort.setValue(res.reasoningEffort);
}

// 导出、统计、定位未挂 turnId 的消息等显式全量能力才翻完所有页；
// 切换会话和自动同步都不走这里。
async function fetchAllThreadTurns(threadId) {
  const turns = [];
  let cursor = null;
  for (let page = 0; page < 30; page++) {
    const res = await rpc('thread/turns/list', {
      threadId,
      limit: 100,
      sortDirection: 'asc',
      itemsView: 'full',
      cursor,
    });
    turns.push(...(res?.data || []));
    cursor = res?.nextCursor || null;
    if (!cursor) break;
  }
  return turns;
}

function paintLoadEarlierState() {
  const btn = $('#messages [data-load-earlier]');
  if (!btn) return;
  btn.disabled = !!state.historyLoading;
  btn.classList.toggle('loading', !!state.historyLoading);
  btn.textContent = state.historyLoading ? '加载中…' : `加载更早的 ${HISTORY_PAGE_TURNS} 轮`;
}

function syncLoadEarlierButton() {
  const box = $('#messages');
  if (!box) return;
  const el = box.querySelector('.history-more');
  const html = loadEarlierHtml();
  if (!html) { if (el) el.remove(); return; }
  if (el) el.outerHTML = html;
  else box.insertAdjacentHTML('afterbegin', html);
}

/* 消息区 id → Element 索引：流式绘制/滚动热路径不再按属性扫描整棵消息树。 */
const messageNodes = new Map();

function registerMessageNode(id, node) {
  if (id && node) messageNodes.set(id, node);
  return node;
}

/** 索引未命中时兜底查一次并写回，保证别的路径新建的节点也能找到。 */
function messageNode(id) {
  if (!id) return null;
  let node = messageNodes.get(id);
  if (node && !node.isConnected) {
    messageNodes.delete(id);
    node = null;
  }
  if (node) return node;
  node = $(`#messages .item[data-id="${cssEsc(id)}"]`);
  if (node) messageNodes.set(id, node);
  return node;
}

function removeMessageNode(id) {
  const node = messageNode(id);
  if (node) node.remove();
  messageNodes.delete(id);
}

function clearMessageNodes() {
  messageNodes.clear();
}

/** 把一页更早的轮次增量前插到消息区顶部；不整窗重建。 */
function prependTurns(entries) {
  const box = $('#messages');
  if (!box || !entries.length) return;
  invalidateRailModel();
  const existing = new Set(box.children);
  const beforeOrderLen = state.order.length;
  for (const entry of entries) {
    for (const item of entry.turn.items || []) {
      upsertItem(item, { final: item.status !== 'inProgress', turnId: entry.turn.id });
      const stored = state.items.get(item.id);
      if (stored) { stored._turnId = entry.turn.id; stored._prevTurnId = entry.prevTurnId; }
    }
  }
  const addedIds = state.order.slice(beforeOrderLen);
  if (addedIds.length) {
    state.order.splice(beforeOrderLen);
    state.order.unshift(...addedIds);
  }
  const more = box.querySelector('.history-more');
  const anchor = more ? more.nextElementSibling : box.firstElementChild;
  const addedNodes = [...box.children].filter((node) => !existing.has(node));
  for (const node of addedNodes) {
    if (anchor && node !== anchor) box.insertBefore(node, anchor);
  }
}

/** 窗口裁剪：把被释放的轮次从 state、DOM 与相关缓存里一并清掉。 */
function dropTurns(ids) {
  const gone = new Set(ids.filter(Boolean));
  if (!gone.size) return;
  invalidateRailModel();
  const goneItems = new Set();
  for (const id of state.order) {
    const it = state.items.get(id);
    if (it && gone.has(it._turnId)) goneItems.add(id);
  }
  const goneBlocks = new Set([...gone].map((turnId) => 'team:' + turnId));
  for (const id of goneBlocks) if (state.items.has(id)) goneItems.add(id);
  state.order = state.order.filter((id) => !goneItems.has(id));
  for (const id of goneItems) state.items.delete(id);
  for (const [itemId, blockId] of [...state.absorbed]) {
    if (goneItems.has(itemId) || goneBlocks.has(blockId)) state.absorbed.delete(itemId);
  }
  state.historyTurns = (state.historyTurns || []).filter((t) => !gone.has(t?.id));
  for (const turnId of gone) {
    artifactCache.delete(turnId);
    if (relinkTimers.has(turnId)) { clearTimeout(relinkTimers.get(turnId)); relinkTimers.delete(turnId); }
  }
  for (const id of goneItems) {
    state.pendingPaint.delete(id);
    removeMessageNode(id);
    for (const key of [...openState.keys()]) {
      if (key === id || key.endsWith(':' + id) || key.startsWith(id + ':')) openState.delete(key);
    }
  }
  markdownHtmlCache.deleteWhere((key) => {
    const cut = key.indexOf(':');
    return cut > 0 && goneItems.has(key.slice(0, cut));
  });
  invalidateRailPositions();
  scheduleRailRender();
  scheduleActivityLayout();
  updateTurnCount();
  updateEmpty();
  updateLatest();
}

async function loadEarlierTurns() {
  const tid = state.threadId;
  const cursor = state.historyCursor;
  if (!tid || !cursor || state.historyLoading) return false;
  state.historyLoading = true;
  paintLoadEarlierState();
  try {
    const page = await rpc('thread/turns/list', turnsPageParams(tid, cursor, HISTORY_PAGE_TURNS));
    if (state.threadId !== tid) return false;
    const older = pageTurnsAsc(page);
    const known = new Set((state.historyTurns || []).map((t) => t?.id));
    const merged = mergeOlderTurns(state.historyTurns, older);
    const { turns: kept, trimmed } = trimWindowTurns(merged, {
      limit: HISTORY_WINDOW_TURNS, running: state.running, activeTurnId: state.turnId,
    });
    const keptIds = new Set(kept.map((t) => t?.id));
    const freshIds = new Set(older
      .filter((t) => t?.id && !known.has(t.id) && keptIds.has(t.id))
      .map((t) => t.id));
    const entries = windowedEntries(kept).filter((entry) => freshIds.has(entry.turn?.id));

    const box = $('#messages');
    const wasNearBottom = state.nearBottom;
    const beforeHeight = box ? box.scrollHeight : 0;
    const beforeTop = box ? box.scrollTop : 0;

    state.historyCursor = page?.nextCursor || null;
    state.historyLoading = false;
    rebuilding = true;
    try {
      prependTurns(entries);
    } finally {
      rebuilding = false;
    }
    if (trimmed.length) {
      dropTurns(trimmed.map((t) => t?.id));
      state.historyTailTrimmed = true;
    }
    state.historyTurns = slimTurns(kept);
    if (box) {
      if (wasNearBottom) { state.nearBottom = true; box.scrollTop = box.scrollHeight; }
      else { state.nearBottom = false; box.scrollTop = beforeTop + (box.scrollHeight - beforeHeight); }
    }
    syncLoadEarlierButton();
    updateEmpty();
    updateTurnCount();
    updateLatest();
    paintLoadEarlierState();
    hideErrorBanner('history');
    return true;
  } catch (err) {
    if (state.threadId === tid) {
      reportOperationError(err, () => {
        if (state.threadId === tid) return loadEarlierTurns();
      }, 'history', '加载更早消息失败');
    }
    return false;
  } finally {
    if (state.threadId === tid) {
      state.historyLoading = false;
      paintLoadEarlierState();
    }
  }
}

// 会话用量平时靠 localStorage 缓存；换端口、换浏览器或清过站点数据后本地是
// 空的，就会出现「有轮次、没有 token/缓存」。这里回退到服务端从 Codex 的会话
// rollout 里还原的累计用量，只在比本地更新（token 更多）时覆盖。
async function restoreUsageFromServer(id) {
  try {
    const r = await fetch(withBase('api/thread-usage?threadId=' + encodeURIComponent(id)), { credentials: 'same-origin' });
    if (!r.ok) return;
    const j = await r.json();
    if (!j.ok || !j.usage || state.threadId !== id) return;
    const cur = Number(state.usage?.total?.totalTokens || 0);
    const next = Number(j.usage.total?.totalTokens || 0);
    if (next <= cur) return;
    state.usage = j.usage;
    try { LS.set('usage:' + id, j.usage); } catch { /* 配额满时忽略 */ }
    paintUsage();
    paintStats();
  } catch { /* 服务端不可用就保持现状 */ }
}

let resumeSeq = 0;
let resumeAbort = null;

async function resumeThread(id, { silent = false, keepDraft = false } = {}) {
  if (switchConfirmActive) {
    toast('正在确认切换 provider，请先完成确认');
    return;
  }
  const seq = ++resumeSeq;
  if (resumeAbort) resumeAbort.abort();
  const abort = new AbortController();
  resumeAbort = abort;
  state.switchingTo = id;
  cancelHistoryRender();
  hideErrorBanner();
  paintSwitching();

  try {
    let res;
    try {
      res = await rpc('thread/resume', { threadId: id, excludeTurns: true }, undefined, { signal: abort.signal });
    } catch (err) {
      if (err?.name === 'AbortError' || seq !== resumeSeq) return;
      // Empty threads have no rollout yet; metadata-only read still works.
      const r = await rpc('thread/read', { threadId: id }, undefined, { signal: abort.signal });
      res = { thread: r.thread || {}, model: r.thread?.model, modelProvider: r.thread?.modelProvider, approvalPolicy: null, sandbox: null };
    }
    if (seq !== resumeSeq) return;
    const thread = res.thread || {};
    if (!thread.id) throw new Error('会话不存在');

    // 首屏只取最近一页；更早的轮次由顶部按钮按需补。
    let turns = [];
    let cursor = null;
    try {
      const page = await rpc('thread/turns/list', turnsPageParams(id, null, HISTORY_PAGE_TURNS), undefined, { signal: abort.signal });
      if (seq !== resumeSeq) return;
      turns = pageTurnsAsc(page);
      cursor = page?.nextCursor || null;
    } catch (err) {
      if (err?.name === 'AbortError' || seq !== resumeSeq) return;
      // 最近一页都取不到时不提交切换，保留上一次画面并提示失败。
      throw err;
    }
    thread.turns = turns.length ? turns : (thread.turns || []);

    if (state.queue.length) {
      toast('已切换会话，之前排队的消息已丢弃');
      state.queue = [];
      paintQueue();
    }

    state.threadId = id;
    state.switchingTo = null;
    state.turnId = null;
    state.historyCursor = cursor;
    state.historyLoading = false;
    state.historyTailTrimmed = false;
    state.lastSyncAt = Date.now();
    loadArtifactTurns(id, { paint: false });
    state.title = threadLabel(thread);
    clearDoneUnread(id);
    hideErrorBanner('resume');
    state.usage = LS.get('usage:' + id, null) || null;
    loadTurnUsage(id);
    paintUsage();
    paintStats();
    applyResumeSettings(res, thread);

    const activeTurn = [...(thread.turns || [])].reverse().find((t) => t.status === 'inProgress');
    state.turnId = activeTurn ? activeTurn.id : null;
    const st = thread.status || {};
    state.running = st.type === 'active';
    state.awaiting = (st.activeFlags || []).some((f) => f === 'waitingOnApproval' || f === 'waitingOnUserInput');
    const targetMeta = metaOf(id);
    const wasUnread = targetMeta.unread;
    targetMeta.unread = false;
    targetMeta.running = state.running;
    if (wasUnread) {
      state.readQueue = enqueueRead(state.readQueue, id, attentionReadLimitOf(state.settings));
    }

    LS.set('threadId', id);
    if (state.cwd) LS.set('last:' + state.cwd, id);
    if (!keepDraft) loadDraft();

    convoView.mode = 'chat';
    applyConvoView();
    rebuildFromThread(thread, { progressive: true });
    paintSwitching();
    scrollToBottom(true);

    // 首帧之后再刷新右栏、侧栏和用量，不挡会话内容出现。
    requestAnimationFrame(() => {
      if (state.threadId !== id) return;
      paintHeader();
      schedulePaintWorkspaces();
      refreshArtifacts();
      updateStatus();
      prefetchThreadChanges(id);
      restoreUsageFromServer(id);
      scheduleArtifactGitRefresh();
    });

    if (!silent) toast('已载入会话');
  } catch (err) {
    if (seq === resumeSeq && state.switchingTo === id) {
      state.switchingTo = null;
      paintSwitching();
    }
    if (seq !== resumeSeq || err?.name === 'AbortError') return;
    reportOperationError(err, () => {
      resumeThread(id, { silent, keepDraft }).catch(() => {});
    }, 'resume', '读取会话失败');
    throw err;
  } finally {
    if (resumeAbort === abort) resumeAbort = null;
  }
}

function newThread(clearStorage = true, { focus = true } = {}) {
  if (switchConfirmActive) {
    toast('正在确认切换 provider，请先完成确认');
    return;
  }
  resumeSeq++;
  hideErrorBanner();
  closeMsgSearch({ restoreFocus: false });
  closeQuickSwitch({ restoreFocus: false });
  if (resumeAbort) { resumeAbort.abort(); resumeAbort = null; }
  state.switchingTo = null;
  cancelHistoryRender();
  clearTaskFlags();
  if (state.queue.length) {
    state.queue = [];
    paintQueue();
  }
  state.threadId = null;
  state.turnId = null;
  // 新对话不继承上一个线程的 provider 确认与临时模型对。
  state.threadProvider = '';
  state.threadSource = '';
  state.modelExplicit = false;
  state.sessionModel = null;
  if (state.ddModel && state.modelChoice && !state.models.some((m) => CdxModelPair.same(m, state.modelChoice))) {
    buildModelSelect(state.boot || {});
  }
  loadArtifactTurns('', { paint: false });
  state.mergeSig = '';
  state.running = false;
  state.awaiting = false;
  state.title = '新对话';
  closeAgentView();
  state.items.clear();
  state.absorbed.clear();
  state.order = [];
  invalidateRailModel();
  convoView.mode = 'chat';
  applyConvoView();
  refreshArtifacts();
  state.historyTurns = [];
  state.historyCursor = null;
  state.historyLoading = false;
  state.historyTailTrimmed = false;
  state.pendingPaint.clear();
  state.pendingPaintAll = false;
  state.usage = null;
  state.turnUsage = null;
  state.images = [];
  paintUsage();
  paintStats();
  paintAttachments();
  showEmpty();
  paintSwitching();
  paintHeader();
  updateStatus();
  schedulePaintWorkspaces();
  if (clearStorage) LS.set('threadId', '');
  refreshBranch();
  // A new conversation starts from the saved default mode, not the previous
  // thread's override (a resumed thread may carry full access).
  const value = defaultPermissionOf(state.settings);
  state.ddPerm?.setValue(value);
  appliedPermission = value;
  loadDraft();
  // 首屏（boot 里没有上次会话时）不抢焦点：手机上会直接把软键盘弹起来、
  // 把页面顶偏，顶栏被推出视野。用户主动新建（按钮 / ⌘N / /new）仍聚焦。
  if (focus) $('#input')?.focus();
}

/* ---------------------------------------------- 键盘切换与会话内搜索 */

const quickSwitchState = { open: false, items: [], active: 0, lastFocus: null };
const msgSearchState = {
  open: false, seq: 0, timer: 0, results: [], active: -1,
  lastFocus: null, jumpSeq: 0,
};

function quickSwitchCandidates(query) {
  const q = String(query || '').trim().toLowerCase();
  const ordered = orderThreads(
    (state.threads || []).filter((t) => t && t.id),
    state.sort || 'updated',
    threadLabel,
  );
  if (!q) return ordered;
  return ordered.filter((t) => (
    threadLabel(t).toLowerCase().includes(q)
    || String(t.cwd || '').toLowerCase().includes(q)
  ));
}

function paintQuickSwitch() {
  const list = $('#quick-switch-list');
  if (!list) return;
  list.textContent = '';
  const items = quickSwitchState.items;
  if (!items.length) {
    const empty = document.createElement('div');
    empty.className = 'quick-switch-empty';
    empty.textContent = '没有匹配的会话';
    list.appendChild(empty);
    return;
  }
  if (quickSwitchState.active < 0) quickSwitchState.active = 0;
  if (quickSwitchState.active >= items.length) quickSwitchState.active = items.length - 1;
  items.forEach((t, i) => {
    const row = document.createElement('button');
    row.type = 'button';
    row.className = 'quick-switch-row' + (i === quickSwitchState.active ? ' active' : '');
    row.setAttribute('role', 'option');
    row.setAttribute('aria-selected', String(i === quickSwitchState.active));
    row.dataset.quickId = t.id;
    const title = document.createElement('span');
    title.className = 'qs-title';
    title.textContent = threadLabel(t);
    const path = document.createElement('span');
    path.className = 'qs-path';
    path.textContent = t.cwd || '';
    row.append(title, path);
    list.appendChild(row);
  });
  list.querySelector('.quick-switch-row.active')?.scrollIntoView({ block: 'nearest' });
}

function openQuickSwitch() {
  const el = $('#quick-switch');
  const input = $('#quick-switch-input');
  if (!el || !input) return;
  if (!$('#msg-search').hidden) closeMsgSearch({ restoreFocus: false });
  if (!quickSwitchState.open) quickSwitchState.lastFocus = document.activeElement;
  quickSwitchState.open = true;
  el.hidden = false;
  input.value = '';
  quickSwitchState.items = quickSwitchCandidates('');
  quickSwitchState.active = quickSwitchState.items.length ? 0 : -1;
  paintQuickSwitch();
  requestAnimationFrame(() => { input.focus(); input.select(); });
}

function closeQuickSwitch({ restoreFocus = true } = {}) {
  if (!quickSwitchState.open && !$('#quick-switch')) return;
  quickSwitchState.open = false;
  quickSwitchState.items = [];
  quickSwitchState.active = 0;
  const el = $('#quick-switch');
  if (el) el.hidden = true;
  const last = quickSwitchState.lastFocus;
  quickSwitchState.lastFocus = null;
  if (restoreFocus && last && last.isConnected) last.focus();
}

function chooseQuickSwitch(id) {
  const next = id || quickSwitchState.items[quickSwitchState.active]?.id;
  closeQuickSwitch();
  if (!next) return;
  if (next === state.threadId) {
    clearDoneUnread(next);
    return;
  }
  closeMsgSearch({ restoreFocus: false });
  resumeThread(next, { silent: true }).catch(() => {});
}

function maybeSwitchAdjacentSession(delta) {
  const ids = treeFlatten(wsTree);
  const next = neighborSession(ids, state.threadId, delta);
  if (!next || next === state.threadId) return false;
  closeMsgSearch({ restoreFocus: false });
  resumeThread(next, { silent: true }).catch(() => {});
  return true;
}

function isEditableTarget(target) {
  const el = target && target.nodeType === 1 ? target : target?.parentElement;
  if (!el) return false;
  if (el.matches('input, textarea')) return true;
  return !!el.isContentEditable || !!el.closest('[contenteditable=""], [contenteditable="true"]');
}

function scheduleMsgSearch(query) {
  clearTimeout(msgSearchState.timer);
  msgSearchState.timer = 0;
  const q = String(query || '').trim();
  msgSearchState.seq++;
  const seq = msgSearchState.seq;
  const count = $('#msg-search-count');
  if (!q) {
    msgSearchState.results = [];
    msgSearchState.active = -1;
    if (count) count.textContent = '';
    const box = $('#msg-search-results');
    if (box) { box.hidden = true; box.textContent = ''; }
    return;
  }
  if (count) count.textContent = '搜索中…';
  const tid = state.threadId;
  msgSearchState.timer = setTimeout(() => runMsgSearch(q, tid, seq), 200);
}

async function runMsgSearch(query, tid, seq) {
  let j;
  try {
    j = await api(
      '/api/thread-search?threadId=' + encodeURIComponent(tid || '')
      + '&q=' + encodeURIComponent(query) + '&limit=50',
    );
  } catch (err) {
    if (seq !== msgSearchState.seq || tid !== state.threadId || !msgSearchState.open) return;
    j = { ok: false, error: err?.message || '搜索失败' };
  }
  if (seq !== msgSearchState.seq || tid !== state.threadId || !msgSearchState.open) return;
  const count = $('#msg-search-count');
  if (!j.ok) {
    msgSearchState.results = [];
    msgSearchState.active = -1;
    if (count) count.textContent = '搜索失败';
    const box = $('#msg-search-results');
    if (box) { box.hidden = true; box.textContent = ''; }
    return;
  }
  if (j.available === false) {
    msgSearchState.results = [];
    msgSearchState.active = -1;
    if (count) count.textContent = '该会话暂不支持全文搜索';
    const box = $('#msg-search-results');
    if (box) { box.hidden = true; box.textContent = ''; }
    return;
  }
  const matches = Array.isArray(j.matches) ? j.matches : [];
  msgSearchState.results = matches;
  msgSearchState.active = matches.length ? 0 : -1;
  if (count) count.textContent = matches.length
    ? `${matches.length} 条${j.truncated ? '（已截断）' : ''}`
    : '没有匹配';
  paintMsgSearchResults();
}

function paintMsgSearchResults() {
  const box = $('#msg-search-results');
  if (!box) return;
  box.textContent = '';
  const matches = msgSearchState.results;
  box.hidden = !matches.length;
  if (!matches.length) return;
  matches.forEach((m, i) => {
    const row = document.createElement('button');
    row.type = 'button';
    row.className = 'msg-search-hit' + (i === msgSearchState.active ? ' active' : '');
    row.setAttribute('role', 'option');
    row.setAttribute('aria-selected', String(i === msgSearchState.active));
    row.dataset.msgSearchIndex = String(i);
    const role = document.createElement('span');
    role.className = 'hit-role';
    role.textContent = m.role === 'user' ? '你' : (m.role === 'assistant' ? 'AI' : (m.role || '消息'));
    const turn = document.createElement('span');
    turn.className = 'hit-role';
    turn.textContent = m.turnId ? `轮次 ${String(m.turnId).slice(0, 8)}` : '轮次 —';
    const snippet = document.createElement('span');
    snippet.className = 'hit-snippet';
    snippet.textContent = m.snippet || '';
    row.append(role, turn, snippet);
    box.appendChild(row);
  });
  box.querySelector('.msg-search-hit.active')?.scrollIntoView({ block: 'nearest' });
}

async function jumpToSearchMatch(match) {
  const tid = state.threadId;
  if (!tid || !match?.itemId) return;
  const seq = ++msgSearchState.jumpSeq;
  const flash = () => {
    if (seq !== msgSearchState.jumpSeq || tid !== state.threadId) return false;
    const node = document.querySelector(`#messages .item[data-id="${cssEsc(match.itemId)}"]`);
    if (!node) return false;
    node.scrollIntoView({ block: 'center' });
    node.classList.remove('flash');
    void node.offsetWidth;
    node.classList.add('flash');
    setTimeout(() => node.classList.remove('flash'), 1300);
    return true;
  };
  if (flash()) return;

  for (let i = 0; i < 5; i++) {
    if (seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
    if (!state.historyCursor) break;
    const ok = await loadEarlierTurns();
    if (!ok || seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
    if (flash()) return;
  }

  if (seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
  try {
    await resumeThread(tid, { silent: true, keepDraft: true });
  } catch {
    return; // resumeThread 已经在错误条里给出失败原因与重试入口。
  }
  if (seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
  if (flash()) return;

  for (let i = 0; i < 10; i++) {
    if (seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
    if (!state.historyCursor) break;
    const ok = await loadEarlierTurns();
    if (!ok || seq !== msgSearchState.jumpSeq || tid !== state.threadId) return;
    if (flash()) return;
  }
  if (seq === msgSearchState.jumpSeq && tid === state.threadId) {
    toast('该消息在当前会话的较早位置，请加载更早历史', 5200);
  }
}

function openMsgSearch() {
  if (!state.threadId) { toast('先打开一个会话再搜索'); return; }
  const el = $('#msg-search');
  const input = $('#msg-search-input');
  if (!el || !input) return;
  if (quickSwitchState.open) closeQuickSwitch({ restoreFocus: false });
  if (!msgSearchState.open) msgSearchState.lastFocus = document.activeElement;
  msgSearchState.open = true;
  el.hidden = false;
  input.focus();
  input.select();
  if (input.value.trim()) scheduleMsgSearch(input.value);
}

function closeMsgSearch({ restoreFocus = true } = {}) {
  clearTimeout(msgSearchState.timer);
  msgSearchState.timer = 0;
  msgSearchState.seq++;
  msgSearchState.open = false;
  msgSearchState.results = [];
  msgSearchState.active = -1;
  const el = $('#msg-search');
  if (el) el.hidden = true;
  const box = $('#msg-search-results');
  if (box) { box.hidden = true; box.textContent = ''; }
  const count = $('#msg-search-count');
  if (count) count.textContent = '';
  const last = msgSearchState.lastFocus;
  msgSearchState.lastFocus = null;
  if (restoreFocus && last && last.isConnected) last.focus();
}


/* -------------------------------------------------------------- file tree */

const fp = { open: false, root: '', tabs: [], active: '', full: false, cache: new Map(), expanded: new Set(), busy: new Set() };

/* 手机横屏：右栏常驻「对话」Tab，输入区搬进右栏。 */
const PHONE_LANDSCAPE_MQ = '(orientation: landscape) and (any-pointer: coarse) and (max-height: 500px)';
const phoneLandscapeMq = window.matchMedia(PHONE_LANDSCAPE_MQ);
const phoneLandscapeMode = { active: false, wasOpen: false, prevTab: '' };

function isPhoneLandscape() {
  return phoneLandscapeMq.matches;
}

/* 文件树刷新：单飞（同一时间最多一个在途请求）、结果序号、上次成功时间。
 * fpTreeKey 记录当前 DOM 对应的可见行签名，内容没变就不重绘。 */
let fpRefreshing = null;
let fpRefreshSeq = 0;
let fpLastLoadAt = 0;
let fpTreeKey = '';

function relToRoot(p) {
  // 文件树未初始化时（如刚加载、右栏没开），退回当前工作区，保证「添加到会话」仍写相对路径。
  const root = fp.root || state.cwd;
  if (!root) return p;
  if (p === root) return '.';
  return p.startsWith(root + '/') ? p.slice(root.length + 1) : p;
}

function workspaceRoot() {
  return fp.root || state.cwd;
}

function shortPath(p) {
  const home = state.boot?.home || '';
  if (home && p.startsWith(home)) return '~' + p.slice(home.length);
  return p;
}

function insertMention(rel) {
  const input = $('#input');
  const start = input.selectionStart ?? input.value.length;
  const end = input.selectionEnd ?? start;
  const before = input.value.slice(0, start);
  const after = input.value.slice(end);
  const pad = before && !/\s$/.test(before) ? ' ' : '';
  const text = `${pad}@${rel} `;
  input.value = before + text + after;
  const pos = start + text.length;
  input.focus();
  input.setSelectionRange(pos, pos);
  input.dispatchEvent(new Event('input', { bubbles: true }));
  autosize();
  toast(`已添加 @${rel}`, 2600);
}

function hideCtxMenu() {
  const el = $('#ctx-menu');
  if (el) el.hidden = true;
  document.querySelectorAll('.artifact-openwith[aria-expanded="true"], .fileref-editor[aria-expanded="true"], .ws-menu-btn[aria-expanded="true"], .fp-menu-btn[aria-expanded="true"], .ap-menu-btn[aria-expanded="true"], .fp-file-actions[aria-expanded="true"]')
    .forEach((b) => b.setAttribute('aria-expanded', 'false'));
}

function pageSvg(inner = '') {
  return `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.9 1.8h5.1l3.3 3.4v9H3.9z"/><path d="M8.9 1.8v3.6h3.4"/>${inner}</svg>`;
}
const SVG_PAGE = pageSvg();
const SVG_CODE = pageSvg('<path d="M6.1 7.7 4.6 9.3l1.5 1.6M9.9 7.7l1.5 1.6-1.5 1.6M8.7 7.1 7.3 11.5"/>');
const SVG_TAG = pageSvg('<path d="M6.2 7.8 4.6 9.3l1.6 1.5M9.8 7.8l1.6 1.5-1.6 1.5"/>');
const SVG_BRACES = pageSvg('<path d="M7.1 7c-.8 0-1.1.3-1.1 1v.6c0 .6-.3.9-.9.9.6 0 .9.3.9.9v.6c0 .7.3 1 1.1 1M8.9 7c.8 0 1.1.3 1.1 1v.6c0 .6.3.9.9.9-.6 0-.9.3-.9.9v.6c0 .7-.3 1-1.1 1"/>');
const SVG_HASH = pageSvg('<path d="M6.6 7.2 5.9 11.2M10.1 7.2l-.7 4M5.2 8.3h5.6M4.9 9.8h5.6"/>');
const SVG_MD = pageSvg('<path d="M5.1 11.2V7.3l1.7 2 1.7-2v3.9M9.5 7.3v3.4M8.4 9.5l1.1 1.3 1.1-1.3"/>');
const SVG_TERMINAL = pageSvg('<path d="M5.2 7.3 7 9.1l-1.8 1.8M8.3 11h3.2"/>');
const SVG_DOC = pageSvg('<path d="M5.2 7.2h5.6M5.2 9h5.6M5.2 10.8h4"/>');
const SVG_GEAR = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="2.1"/><path d="M8 1.9v1.5M8 12.6v1.5M1.9 8h1.5M12.6 8h1.5M3.7 3.7l1.1 1.1M11.2 11.2l1.1 1.1M12.3 3.7l-1.1 1.1M4.8 11.2l-1.1 1.1"/></svg>';
const SVG_DB = '<svg viewBox="0 0 16 16" aria-hidden="true"><ellipse cx="8" cy="4.2" rx="4.3" ry="1.8"/><path d="M3.7 4.2v7.4c0 1 1.9 1.8 4.3 1.8s4.3-.8 4.3-1.8V4.2M3.7 8c0 1 1.9 1.8 4.3 1.8s4.3-.8 4.3-1.8"/></svg>';
const SVG_FONT = pageSvg('<path d="M5.1 11.4 7.5 6.7h.9l2.5 4.7M6.1 9.8h3.7"/>');
const SVG_VIDEO = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.2" y="3.6" width="11.6" height="8.8" rx="1.8"/><path d="m6.8 6.4 3.3 1.9-3.3 1.9z"/></svg>';
const SVG_AUDIO = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M10.7 3.2v7.1a1.8 1.8 0 1 1-1-1.6M10.7 3.2l2.6-.7v2.3l-2.6.7"/></svg>';
const SVG_SHEET = pageSvg('<path d="M4.8 7.1h6.4v5.3H4.8zM4.8 9.3h6.4M4.8 11.5h6.4M6.9 7.1v5.3M9.1 7.1v5.3"/>');
const SVG_SLIDE = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.2" y="3.2" width="11.6" height="8.2" rx="1.4"/><path d="M5 13.5h6M8 11.4v2.1M5.2 6h5.6M5.2 8h3.6"/></svg>';
const SVG_HEX = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="m8 2.3 4.8 2.8v5.8L8 13.7l-4.8-2.8V5.1z"/><path d="M3.2 5.1 8 7.9l4.8-2.8M8 7.9v5.8"/></svg>';
const SVG_IMAGE = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.1" y="3" width="11.8" height="10" rx="1.6"/><circle cx="5.6" cy="6.3" r="1.05" fill="currentColor" stroke="none"/><path d="M3.2 11.8 6.3 8.7l2.1 2.1 1.7-1.6 2.6 2.6"/></svg>';
const SVG_LOCK = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="3.4" y="6.8" width="9.2" height="6.7" rx="1.3"/><path d="M5.4 6.8V5.1a2.6 2.6 0 0 1 5.2 0v1.7"/></svg>';
const SVG_GIT = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="4.4" cy="3.6" r="1.25"/><circle cx="4.4" cy="12.4" r="1.25"/><circle cx="11.6" cy="5.8" r="1.25"/><path d="M4.4 4.9v6.2M11.6 7.1c0 2.5-3.2 2.1-5.1 3.3"/></svg>';
const SVG_ARCHIVE = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.4" y="2.9" width="11.2" height="3.7" rx="1"/><path d="M3.4 6.6v6.5h9.2V6.6M6.3 9.2h3.4"/></svg>';
const SVG_AGENT = pageSvg('<path d="m7.8 7 .7 1.7 1.7.7-1.7.7-.7 1.7-.7-1.7-1.7-.7 1.7-.7z"/>');
const SVG_BOOK = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 4.1C6.7 3.3 5.1 3.2 3.2 3.5v7.9c1.9-.3 3.5-.2 4.8.5 1.3-.7 2.9-.8 4.8-.5V3.5C10.9 3.2 9.3 3.3 8 4.1z"/><path d="M8 4.1v7.8"/></svg>';
const SVG_LICENSE = pageSvg('<circle cx="8" cy="9.4" r="1.8"/><path d="m7 9.4.7.8 1.4-1.7"/>');
const SVG_HISTORY = pageSvg('<path d="M6.1 7.2v4.3"/><circle cx="6.1" cy="7.3" r=".65"/><circle cx="6.1" cy="9.4" r=".65"/><circle cx="6.1" cy="11.4" r=".65"/><path d="M7.6 9.3h2.4"/>');
const SVG_CONTRIBUTE = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="5.6" cy="5.5" r="1.7"/><path d="M2.7 12.6c.1-2.2 1.2-3.5 2.9-3.5 1 0 1.7.4 2.2 1.2M10.2 9.1h3v3M11.2 12.1 13.3 9"/></svg>';
const SVG_SHIELD = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 2.1 12.2 3.7v3.6c0 2.9-1.7 4.9-4.2 6.1-2.5-1.2-4.2-3.2-4.2-6.1V3.7z"/><path d="m6.1 8 1.3 1.3 2.8-3.1"/></svg>';
const SVG_COMMUNITY = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="4.6" r="1.6"/><circle cx="3.8" cy="6" r="1.2"/><circle cx="12.2" cy="6" r="1.2"/><path d="M4.8 12.6c.1-2.9 1.2-4.3 3.2-4.3s3.1 1.4 3.2 4.3M1.8 12.2c.1-1.8.8-2.8 2.1-2.8M14.2 12.2c-.1-1.8-.8-2.8-2.1-2.8"/></svg>';
const SVG_OWNERS = '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="6.1" cy="5.2" r="1.7"/><path d="M2.9 12.6c.1-2.4 1.2-3.8 3.2-3.8 1.1 0 1.9.4 2.5 1.2"/><circle cx="11.3" cy="10.4" r="2.1"/><path d="m10.2 10.4.8.8 1.4-1.6"/></svg>';

const CONVENTIONAL_FILE_SPECS = {
  agent: { svg: SVG_AGENT, color: iconColor('#b38be8') },
  readme: { svg: SVG_BOOK, color: iconColor('#5aa7e8') },
  license: { svg: SVG_LICENSE, color: iconColor('#c9a45c') },
  changelog: { svg: SVG_HISTORY, color: iconColor('#67c78a') },
  contributing: { svg: SVG_CONTRIBUTE, color: iconColor('#55b8b0') },
  security: { svg: SVG_SHIELD, color: iconColor('#67c78a') },
  'code-of-conduct': { svg: SVG_COMMUNITY, color: iconColor('#e08a5a') },
  codeowners: { svg: SVG_OWNERS, color: iconColor('#d59a62') },
};

function folderIcon(open = false) {
  if (open) {
    return '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.55912 7.93683C2.67584 7.49906 3.0723 7.19446 3.52536 7.19446H13.6491C14.3061 7.19446 14.7846 7.81725 14.6153 8.45209L13.4411 12.856C13.3244 13.2938 12.9279 13.5984 12.4748 13.5984H2.35113C1.69411 13.5984 1.21562 12.9756 1.38489 12.3407L2.55912 7.93683Z" fill="currentColor" opacity="0.16"></path><path d="M13.6491 6.69446C14.6346 6.69453 15.3522 7.62895 15.0983 8.58118L13.9245 12.9845C13.7494 13.6412 13.1539 14.0988 12.4743 14.0988H2.35126C1.36574 14.0988 0.648153 13.1643 0.902044 12.212L2.07587 7.80774C2.25102 7.15128 2.84567 6.69455 3.52509 6.69446H13.6491ZM3.52509 7.69446C3.29865 7.69455 3.10004 7.84674 3.04169 8.06555L1.86786 12.4698C1.78345 12.7872 2.02285 13.0988 2.35126 13.0988H12.4743C12.7007 13.0988 12.8992 12.9463 12.9577 12.7277L14.1325 8.32336C14.2171 8.00598 13.9776 7.69453 13.6491 7.69446H3.52509Z" fill="currentColor"></path><path d="M4.7666 1.90137C5.13227 1.90144 5.48571 2.03525 5.75977 2.27734L7.27246 3.61328C7.36379 3.69382 7.48174 3.73828 7.60352 3.73828H12.3994C13.2276 3.73841 13.8993 4.41005 13.8994 5.23828V6.7168C13.8183 6.70327 13.735 6.69436 13.6494 6.69434H12.8994V5.23828C12.8993 4.96233 12.6754 4.73841 12.3994 4.73828H7.60352C7.23781 4.73828 6.88446 4.60438 6.61035 4.3623L5.09766 3.02637C5.00636 2.94576 4.88838 2.90144 4.7666 2.90137H2.0498C1.77366 2.90137 1.5498 3.12523 1.5498 3.40137V9.78223L0.902344 12.2119C0.648452 13.1642 1.36604 14.0986 2.35156 14.0986H2.0498C1.2214 14.0986 0.549838 13.427 0.549805 12.5986V3.40137C0.549805 2.57294 1.22138 1.90137 2.0498 1.90137H4.7666Z" fill="currentColor"></path></svg>';
  }
  return '<svg viewBox="0 0 16 16" fill="none" stroke-width="1" aria-hidden="true"><path d="M1.50439 3.11059C1.50439 2.55831 1.95211 2.1106 2.50439 2.1106H5.43389C5.67773 2.1106 5.91318 2.19969 6.09593 2.36113L7.71649 3.79265C7.89924 3.95409 8.1347 4.04319 8.3785 4.04319H13.4958C14.0481 4.04319 14.4958 4.4909 14.4958 5.04319V12.8894C14.4958 13.4417 14.0481 13.8894 13.4958 13.8894H2.50439C1.95211 13.8894 1.50439 13.4417 1.50439 12.8894V4.04319V3.11059Z" stroke="currentColor"></path><path d="M3.63501 7.66614H12.3647" stroke="currentColor"></path></svg>';
}

// 暗色主题保留鲜明配色；亮色主题自动压深约 18%，避免黄/青等颜色在白底发飘。
function iconColor(hex) {
  const m = /^#([0-9a-f]{6})$/i.exec(hex);
  if (!m) return hex;
  const n = parseInt(m[1], 16);
  const ch = (v) => Math.round(v * 0.82).toString(16).padStart(2, '0');
  return `light-dark(#${ch((n >> 16) & 255)}${ch((n >> 8) & 255)}${ch(n & 255)}, ${hex})`;
}

const FILE_BADGES = {
  js: ['JS', '#e8c84f'], mjs: ['JS', '#e8c84f'], cjs: ['JS', '#e8c84f'], jsx: ['JSX', '#61dafb'],
  ts: ['TS', '#5aa7e8'], tsx: ['TSX', '#61dafb'], mts: ['TS', '#5aa7e8'], cts: ['TS', '#5aa7e8'],
  py: ['PY', '#6aa9d8'], pyi: ['PY', '#6aa9d8'],
  go: ['GO', '#55c2d8'], rs: ['RS', '#e08a5a'], java: ['JV', '#e06a5a'],
  c: ['C', '#8ea4c8'], h: ['H', '#8ea4c8'], cpp: ['C+', '#6f9ed8'], cc: ['C+', '#6f9ed8'], cxx: ['C+', '#6f9ed8'], hpp: ['H+', '#6f9ed8'], hh: ['H+', '#6f9ed8'],
  cs: ['C#', '#9a7ae0'], rb: ['RB', '#e05a6a'], php: ['PHP', '#8f8fd0'], swift: ['SW', '#e88a5a'],
  kt: ['KT', '#b37ae6'], kts: ['KT', '#b37ae6'], scala: ['SC', '#d05a5a'], sc: ['SC', '#d05a5a'],
  dart: ['DA', '#4aa8c8'], lua: ['LUA', '#6aa7d8'], r: ['R', '#5a9ae0'], clj: ['CLJ', '#7fbf7a'], cljs: ['CLJ', '#7fbf7a'],
  ex: ['EX', '#a07ae0'], exs: ['EX', '#a07ae0'], erl: ['ERL', '#d06a8a'], hrl: ['ERL', '#d06a8a'],
  zig: ['ZIG', '#e0a05a'], nim: ['NIM', '#d0b05a'], sol: ['SOL', '#b08ae0'], pl: ['PL', '#5a9ae0'], pm: ['PL', '#5a9ae0'], jl: ['JL', '#a07ae0'],
  fs: ['F#', '#5aa7e8'], fsx: ['F#', '#5aa7e8'], vb: ['VB', '#8f8fd0'], asm: ['ASM', '#c0a06a'], s: ['S', '#c0a06a'],
  sh: ['SH', '#7ecb7a'], bash: ['SH', '#7ecb7a'], zsh: ['SH', '#7ecb7a'], fish: ['SH', '#7ecb7a'],
  ps1: ['PS', '#7aa8d8'], bat: ['BAT', '#8fbf7a'], cmd: ['CMD', '#8fbf7a'], awk: ['AWK', '#7ecb7a'], sed: ['SED', '#7ecb7a'],
  sql: ['SQL', '#e0b05a'], db: ['DB', '#e0b05a'], sqlite: ['DB', '#e0b05a'], sqlite3: ['DB', '#e0b05a'],
  html: ['<>', '#e8774a'], htm: ['<>', '#e8774a'], xhtml: ['<>', '#e8774a'],
  xml: ['XML', '#a0b8d0'], xsd: ['XML', '#a0b8d0'], wsdl: ['XML', '#a0b8d0'],
  vue: ['V', '#42b883'], svelte: ['S', '#ff6a3d'], astro: ['A', '#ff5d8f'],
  css: ['CSS', '#5aa7e8'], scss: ['CSS', '#d07aa8'], sass: ['CSS', '#d07aa8'], less: ['CSS', '#6aa7d8'], styl: ['CSS', '#8fbf7a'],
  json: ['{}', '#d6c06a'], jsonc: ['{}', '#d6c06a'], json5: ['{}', '#d6c06a'],
  yml: ['Y', '#c08ae0'], yaml: ['Y', '#c08ae0'], toml: ['T', '#c08ae0'], ini: ['I', '#a8b0c0'], conf: ['C', '#a8b0c0'], cfg: ['C', '#a8b0c0'], properties: ['P', '#a8b0c0'], env: ['E', '#d0a26a'],
  hcl: ['HCL', '#9a7ae6'], tf: ['TF', '#9a7ae6'], tfvars: ['TF', '#9a7ae6'], nix: ['NIX', '#7aa8d8'],
  md: ['MD', '#7fa8d8'], mdx: ['MD', '#7fa8d8'], markdown: ['MD', '#7fa8d8'], txt: ['TXT', '#9aa3ad'], log: ['TXT', '#9aa3ad'],
  csv: ['CSV', '#67c78a'], tsv: ['CSV', '#67c78a'], xls: ['XLS', '#67c78a'], xlsx: ['XLS', '#67c78a'], ods: ['ODS', '#67c78a'],
  pdf: ['PDF', '#e05a5a'], doc: ['DOC', '#5a9ae0'], docx: ['DOC', '#5a9ae0'], rtf: ['RTF', '#5a9ae0'], odt: ['DOC', '#5a9ae0'],
  ppt: ['PPT', '#e07a5a'], pptx: ['PPT', '#e07a5a'], key: ['KEY', '#e07a5a'], odp: ['PPT', '#e07a5a'],
  mp4: ['MP4', '#b47ae6'], mov: ['MOV', '#b47ae6'], webm: ['WEB', '#b47ae6'], mkv: ['MKV', '#b47ae6'], avi: ['AVI', '#b47ae6'], m4v: ['MP4', '#b47ae6'],
  mp3: ['MP3', '#e07ab0'], wav: ['WAV', '#e07ab0'], ogg: ['OGG', '#e07ab0'], flac: ['FL', '#e07ab0'], m4a: ['M4A', '#e07ab0'], aac: ['AAC', '#e07ab0'],
  woff: ['F', '#e06a6a'], woff2: ['F', '#e06a6a'], ttf: ['F', '#e06a6a'], otf: ['F', '#e06a6a'], eot: ['F', '#e06a6a'],
  wasm: ['WA', '#9a7ae6'], proto: ['PB', '#8fa8d8'], graphql: ['GQL', '#e05aa0'], gql: ['GQL', '#e05aa0'],
  ipynb: ['IPY', '#e0a05a'], gradle: ['G', '#7ecb7a'], lock: ['LK', '#c9a45c'],
};

const IMAGE_EXTS = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico', 'bmp', 'avif']);
const ARCHIVE_EXTS = new Set(['zip', 'tar', 'gz', 'tgz', 'bz2', 'xz', 'rar', '7z']);
const CODE_EXTS = new Set(['js', 'mjs', 'cjs', 'jsx', 'ts', 'tsx', 'mts', 'cts', 'py', 'pyi', 'go', 'rs', 'java', 'c', 'h', 'cc', 'cpp', 'cxx', 'hpp', 'hh', 'cs', 'rb', 'php', 'swift', 'kt', 'kts', 'scala', 'sc', 'dart', 'lua', 'r', 'clj', 'cljs', 'ex', 'exs', 'erl', 'hrl', 'zig', 'nim', 'sol', 'pl', 'pm', 'jl', 'fs', 'fsx', 'vb', 'asm', 's']);
const TAG_EXTS = new Set(['html', 'htm', 'xhtml', 'xml', 'xsd', 'wsdl', 'vue', 'svelte', 'astro']);
const BRACE_EXTS = new Set(['json', 'jsonc', 'json5', 'yml', 'yaml', 'toml', 'ini', 'conf', 'cfg', 'properties', 'hcl', 'tf', 'tfvars', 'nix']);
const HASH_EXTS = new Set(['css', 'scss', 'sass', 'less', 'styl']);
const TERM_EXTS = new Set(['sh', 'bash', 'zsh', 'fish', 'ps1', 'bat', 'cmd', 'awk', 'sed']);
const DB_EXTS = new Set(['sql', 'db', 'sqlite', 'sqlite3']);
const SHEET_EXTS = new Set(['csv', 'tsv', 'xls', 'xlsx', 'ods', 'ipynb']);
const VIDEO_EXTS = new Set(['mp4', 'mov', 'webm', 'mkv', 'avi', 'm4v']);
const AUDIO_EXTS = new Set(['mp3', 'wav', 'ogg', 'flac', 'm4a', 'aac']);
const FONT_EXTS = new Set(['woff', 'woff2', 'ttf', 'otf', 'eot']);
const DOC_EXTS = new Set(['doc', 'docx', 'rtf', 'odt']);
const SLIDE_EXTS = new Set(['ppt', 'pptx', 'key', 'odp']);

function fileSpec(name) {
  const base = String(name || '').toLowerCase();
  const role = conventionalFileRole(name);
  if (role === 'agent') return { ...CONVENTIONAL_FILE_SPECS[role], badge: conventionalFileBadge(name) };
  if (role) return CONVENTIONAL_FILE_SPECS[role];
  const ext = base.includes('.') ? base.slice(base.lastIndexOf('.') + 1) : '';
  if (base === 'dockerfile' || base.startsWith('dockerfile.') || base === 'containerfile') {
    return { svg: SVG_GEAR, color: iconColor('#5aa7e8'), badge: 'DK' };
  }
  if (base === 'makefile' || base === 'gnumakefile' || base === 'cmakelists.txt') {
    return { svg: SVG_GEAR, color: iconColor('#c0a06a'), badge: 'MK' };
  }
  if (base === '.gitignore' || base === '.gitattributes' || base === '.gitmodules' || base === '.gitkeep') {
    return { svg: SVG_GIT, color: iconColor('#e08a5a') };
  }
  if (base === '.env' || base.startsWith('.env.')) return { svg: SVG_GEAR, color: iconColor('#d0a26a'), badge: 'E' };
  if (base === 'go.mod' || base === 'go.sum') return { svg: SVG_PAGE, color: iconColor('#55c2d8'), badge: 'GO' };
  if (base === 'package.json' || base === 'package-lock.json') return { svg: SVG_BRACES, color: iconColor('#d6c06a'), badge: '{}' };
  if (base === 'cargo.toml' || base === 'cargo.lock') return { svg: SVG_BRACES, color: iconColor('#e08a5a'), badge: 'RS' };
  if (IMAGE_EXTS.has(ext)) return { svg: SVG_IMAGE, color: iconColor('#7fbf9a') };
  if (ARCHIVE_EXTS.has(ext)) return { svg: SVG_ARCHIVE, color: iconColor('#c0a06a') };
  if (ext === 'lock' || base.endsWith('.lock')) return { svg: SVG_LOCK, color: iconColor('#c9a45c') };
  const badge = FILE_BADGES[ext];
  if (badge) {
    let svg = SVG_PAGE;
    if (CODE_EXTS.has(ext)) svg = SVG_CODE;
    else if (TAG_EXTS.has(ext)) svg = SVG_TAG;
    else if (BRACE_EXTS.has(ext)) svg = SVG_BRACES;
    else if (HASH_EXTS.has(ext)) svg = SVG_HASH;
    else if (TERM_EXTS.has(ext)) svg = SVG_TERMINAL;
    else if (DB_EXTS.has(ext)) svg = SVG_DB;
    else if (SHEET_EXTS.has(ext)) svg = SVG_SHEET;
    else if (VIDEO_EXTS.has(ext)) svg = SVG_VIDEO;
    else if (AUDIO_EXTS.has(ext)) svg = SVG_AUDIO;
    else if (FONT_EXTS.has(ext)) svg = SVG_FONT;
    else if (DOC_EXTS.has(ext)) svg = SVG_DOC;
    else if (SLIDE_EXTS.has(ext)) svg = SVG_SLIDE;
    else if (ext === 'md' || ext === 'mdx' || ext === 'markdown') svg = SVG_MD;
    else if (ext === 'wasm' || ext === 'proto' || ext === 'graphql' || ext === 'gql') svg = SVG_HEX;
    return { svg, color: iconColor(badge[1]), badge: badge[0] };
  }
  return { svg: SVG_PAGE, color: iconColor('#8a9099') };
}

function fileIconParts(name) {
  const spec = fileSpec(name);
  return {
    color: spec.color,
    html: spec.svg + (spec.badge ? `<span class="fp-badge">${esc(spec.badge)}</span>` : ''),
  };
}

function openerLabel(id) {
  const list = Array.isArray(state.boot?.openers) && state.boot.openers.length ? state.boot.openers : OPENER_FALLBACK;
  const hit = [...list, ...OPENER_FALLBACK].find((o) => o.id === id);
  return hit?.label || id;
}

function openerMenuLabel(opener) {
  return opener?.defaultBrowser ? `${opener.label} · 系统默认` : (opener?.label || '');
}

function revealLabel() {
  const platform = String(state.boot?.platform || '');
  if (platform.startsWith('darwin')) return '在 Finder 中显示';
  if (platform.startsWith('windows')) return '在资源管理器中显示';
  return '在文件管理器中显示';
}

async function revealPath(file) {
  try {
    const j = await api('/api/reveal', { path: file, cwd: state.cwd });
    if (!j.ok) throw new Error(j.error?.message || '显示失败');
  } catch (err) {
    toast(err.message || '显示失败');
  }
}

function revealMenuItem(file) {
  return { label: revealLabel(), action: () => revealPath(file) };
}

async function copyPathText(path, label) {
  const ok = await copyText(path);
  if (ok) toast(`已复制${label}`, 2200);
  else toast(`复制${label}失败`, 4000);
}

function copyAbsolutePath(path) {
  return copyPathText(path, '绝对路径');
}

function copyRelativePath(path) {
  return copyPathText(path, '相对路径');
}

function absolutePathMenuItem(path) {
  return { label: '复制绝对路径', action: () => copyAbsolutePath(path) };
}

function relativePathMenuItem(path) {
  const relative = relativePathForCopy(path, workspaceRoot());
  if (relative == null) return null;
  return { label: '复制相对路径', action: () => copyRelativePath(relative) };
}

function pathMenuItems(path) {
  return [relativePathMenuItem(path), absolutePathMenuItem(path)].filter(Boolean);
}

// Real system app icons, converted from the installed .icns bundles by the
// server. Rendering a hand-drawn logo at 16px never reads as the real app.
function openerIcon(id) {
  return `<img class="opener-ico" src="${withBase(`/api/appicon/${encodeURIComponent(id)}`)}" alt="" aria-hidden="true" draggable="false" data-opener="${esc(id)}">`;
}

document.addEventListener('error', (ev) => {
  const img = ev.target;
  if (!(img instanceof HTMLImageElement) || !img.classList.contains('opener-ico')) return;
  const id = img.dataset.opener || 'default';
  const span = document.createElement('span');
  span.className = 'opener-ico fallback';
  span.title = openerLabel(id);
  span.innerHTML = isBrowserOpener(id) ? SVG_BROWSER : SVG_OPEN_OTHER;
  img.replaceWith(span);
}, true);

function openCtxMenu(x, y, items) {
  const el = $('#ctx-menu');
  el.innerHTML = '';
  el.classList.remove('sub-left');
  for (const item of items) {
    if (item.sep) {
      const sep = document.createElement('div');
      sep.className = 'cm-sep';
      el.appendChild(sep);
      continue;
    }
    const wrap = document.createElement('div');
    wrap.className = 'cm-wrap';
    const hasCheck = Object.prototype.hasOwnProperty.call(item, 'checked');
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'cm-item' + (item.danger ? ' danger' : '') + (item.checked ? ' sel' : '');
    b.disabled = Boolean(item.disabled);
    b.innerHTML = `<span class="cm-label">${esc(item.label)}</span>`
      + (item.icon ? `<span class="cm-right">${item.icon}${item.submenu ? '<span class="cm-chev">›</span>' : ''}</span>` : (item.submenu ? '<span class="cm-right"><span class="cm-chev">›</span></span>' : ''))
      + (hasCheck ? '<span class="cm-check">✓</span>' : '');
    b.addEventListener('click', (ev) => {
      ev.stopPropagation();
      hideCtxMenu();
      item.action?.();
    });
    wrap.appendChild(b);
    if (item.submenu) {
      const sub = document.createElement('div');
      sub.className = 'cm-sub';
      for (const child of item.submenu) {
        const sb = document.createElement('button');
        sb.type = 'button';
        sb.className = 'cm-item' + (child.checked ? ' sel' : '');
        sb.disabled = Boolean(child.disabled);
        sb.innerHTML = `<span class="cm-ico">${child.icon || ''}</span><span class="cm-label">${esc(child.label)}</span><span class="cm-check">✓</span>`;
        sb.addEventListener('click', (ev) => {
          ev.stopPropagation();
          hideCtxMenu();
          child.action?.();
        });
        sub.appendChild(sb);
      }
      wrap.appendChild(sub);
    }
    el.appendChild(wrap);
  }
  el.hidden = false;
  el.style.left = '0px';
  el.style.top = '0px';
  const rect = el.getBoundingClientRect();
  const left = Math.max(8, Math.min(x, window.innerWidth - rect.width - 8));
  const top = Math.max(8, Math.min(y, window.innerHeight - rect.height - 8));
  el.style.left = `${left}px`;
  el.style.top = `${top}px`;
  if (left + rect.width + 220 > window.innerWidth) el.classList.add('sub-left');
}

function openCtxMenuAtEvent(e, target, items) {
  let x = e.clientX;
  let y = e.clientY;
  if (!x && !y && target?.getBoundingClientRect) {
    const rect = target.getBoundingClientRect();
    x = rect.left + Math.min(18, rect.width / 2);
    y = rect.bottom + 4;
  }
  openCtxMenu(x, y, items);
}

function openFpFileActions(button, tab) {
  const file = fileTabPath(tab, state.cwd);
  if (!file) return;
  hideCtxMenu();
  button.setAttribute('aria-expanded', 'true');
  const rect = button.getBoundingClientRect();
  openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(file));
}

async function openInTerminal(file) {
  try {
    const j = await api('/api/open-terminal', { path: file });
    if (!j.ok) throw new Error(j.error?.message || '打开终端失败');
  } catch (err) {
    toast(err.message || '打开终端失败');
  }
}

async function openWith(file, app, line = 1) {
  try {
    const j = await api('/api/open', { path: file, line: Number(line) || 1, app });
    if (!j.ok) throw new Error(j.error?.message || '打开失败');
    return true;
  } catch (err) {
    toast(err.message || '打开失败');
    return false;
  }
}

async function chooseOpener(file, app, line = 1) {
  if (!(await openWith(file, app, line))) return;
  try {
    const automatic = openerCatalog(file).some((o) => o.id === app && o.defaultBrowser);
    const j = await api('/api/openers/default', { kind: openerKind(file), id: automatic ? '' : app });
    if (!j.ok) throw new Error(j.error?.message || '保存默认打开方式失败');
    if (state.boot) state.boot.openPreferences = j.preferences || state.boot.openPreferences;
    toast('已设为默认打开方式', 1800);
  } catch (err) {
    toast(err.message || '保存默认打开方式失败');
  }
}

const OPENER_FALLBACK = [
  { id: 'zed', label: 'Zed', available: true, kind: 'general' },
  { id: 'code', label: 'VS Code', available: true, kind: 'general' },
  { id: 'cursor', label: 'Cursor', available: true, kind: 'general' },
  { id: 'finder', label: 'Finder', available: true, kind: 'general' },
  { id: 'default', label: '系统默认应用', available: true, kind: 'general' },
];

function openerCatalog(file = '') {
  const list = Array.isArray(state.boot?.openers) && state.boot.openers.length ? state.boot.openers : OPENER_FALLBACK;
  return compatibleOpeners(list, file);
}

function currentOpener(file = '') {
  return resolveCurrentOpener(file, state.boot?.openers || OPENER_FALLBACK, state.boot?.openPreferences || {}, state.boot?.defaultOpener || '');
}

function editorMenuItems(file, line = 1) {
  const current = currentOpener(file);
  return openerCatalog(file).map((o) => ({
    label: openerMenuLabel(o),
    icon: openerIcon(o.id),
    checked: o.id === current,
    action: () => chooseOpener(file, o.id, line),
  }));
}

const TERMINAL_SVG = '<svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m3 4.5 3 3-3 3M8 11h5"/><rect x="1.5" y="2" width="13" height="12" rx="2"/></svg>';

function terminalMenuItem(path) {
  return { label: '使用终端打开', icon: TERMINAL_SVG, action: () => openInTerminal(path) };
}

function fileMenuItems(file, { terminal = false } = {}) {
  const rel = relToRoot(file);
  const current = currentOpener(file);
  return [
    { label: '添加到会话', action: () => insertMention(rel) },
    { sep: true },
    {
      label: '打开文件',
      icon: openerIcon(current),
      action: () => openWith(file, current),
      submenu: openerCatalog(file).map((o) => ({
        label: openerMenuLabel(o),
        icon: openerIcon(o.id),
        checked: o.id === current,
        action: () => chooseOpener(file, o.id),
      })),
    },
    ...(terminal ? [terminalMenuItem(file)] : []),
    ...pathMenuItems(file),
    revealMenuItem(file),
  ];
}

const WS_PIN_SVG = '<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/></svg>';

function dirMenuItems(dir, withPin = false, { terminal = false } = {}) {
  if (!withPin) return [
    { label: '添加到会话', action: () => insertMention(relToRoot(dir)) },
    ...(terminal ? [terminalMenuItem(dir)] : []),
    ...pathMenuItems(dir),
    revealMenuItem(dir),
  ];
  const entry = (state.workspaces || []).find((w) => w.path === dir);
  const pinItem = entry?.pinned
    ? { label: '取消置顶', action: () => setWorkspacePinned(dir, false) }
    : { label: '置顶', action: () => setWorkspacePinned(dir, true) };
  return [pinItem, ...(terminal ? [terminalMenuItem(dir)] : []), absolutePathMenuItem(dir), revealMenuItem(dir)];
}

async function setWorkspacePinned(p, pinned) {
  try {
    const j = await api('/api/workspaces', { op: pinned ? 'pin' : 'unpin', path: p });
    if (!j.ok) {
      toast(j.error?.message || (pinned ? '置顶失败' : '取消置顶失败'));
      return;
    }
    state.workspaces = j.workspaces || [];
    state.hidden = j.hidden || state.hidden;
    schedulePaintWorkspaces();
    if (j.evicted > 0) toast('已置顶，自动取消 1 个较早的置顶');
  } catch (err) {
    toast(err.message || '操作失败');
  }
}

function wsRowIndex(path) {
  return (state.workspaces || []).findIndex((w) => w.path === path);
}

function clearWsDropMarks(tree) {
  tree.querySelectorAll('.ws-row.drop-before, .ws-row.drop-after, .ws-row.drop-blocked')
    .forEach((el) => el.classList.remove('drop-before', 'drop-after', 'drop-blocked'));
}

async function persistWorkspaceOrder(prevList) {
  try {
    const paths = (state.workspaces || []).map((w) => w.path);
    const j = await api('/api/workspaces', { op: 'reorder', paths });
    if (!j.ok) throw new Error(j.error?.message || '排序保存失败');
    state.workspaces = j.workspaces || [];
    state.hidden = j.hidden || state.hidden;
    schedulePaintWorkspaces();
  } catch (err) {
    state.workspaces = prevList;
    schedulePaintWorkspaces();
    toast(err.message || '排序保存失败');
  }
}

async function fpLoad(dir) {
  if (fp.cache.has(dir) || fp.busy.has(dir)) return;
  fp.busy.add(dir);
  try {
    const j = await api('/api/fs?files=1&path=' + encodeURIComponent(dir));
    if (!j.ok) throw new Error(j.error?.message || '读取目录失败');
    fp.cache.set(dir, j.entries || []);
  } finally {
    fp.busy.delete(dir);
  }
}

function fpRow(entry, depth) {
  const row = document.createElement('div');
  row.className = 'fp-row';
  row.dataset.path = entry.path;
  row.dataset.type = entry.type;
  row.dataset.depth = String(depth);
  row.style.paddingLeft = `${8 + depth * 14}px`;
  row.setAttribute('role', 'treeitem');
  if (entry.type === 'dir') {
    const open = fp.expanded.has(entry.path);
    row.setAttribute('aria-expanded', open ? 'true' : 'false');
    const caret = document.createElement('span');
    caret.className = 'fp-caret' + (open ? ' open' : '');
    caret.innerHTML = '<svg viewBox="0 0 10 10" aria-hidden="true"><path d="M3.2 1.4 8.2 5 3.2 8.6Z" fill="currentColor"/></svg>';
    const icon = document.createElement('span');
    icon.className = 'fp-icon fp-icon-dir';
    icon.innerHTML = folderIcon(open);
    const name = document.createElement('span');
    name.className = 'fp-name';
    name.textContent = entry.name;
    row.append(caret, icon, name);
  } else {
    const spacer = document.createElement('span');
    spacer.className = 'fp-spacer';
    const icon = document.createElement('span');
    icon.className = 'fp-icon';
    const iconSpec = fileIconParts(entry.name);
    icon.style.color = iconSpec.color;
    icon.innerHTML = iconSpec.html;
    const name = document.createElement('span');
    name.className = 'fp-name fp-file';
    name.textContent = entry.name;
    row.append(spacer, icon, name);
  }
  const menu = document.createElement('button');
  menu.type = 'button';
  menu.className = 'mini fp-menu-btn';
  menu.dataset.act = 'menu';
  menu.textContent = '⋯';
  menu.title = '文件操作';
  menu.setAttribute('aria-label', `文件操作：${entry.name}`);
  menu.setAttribute('aria-haspopup', 'menu');
  menu.setAttribute('aria-expanded', 'false');
  row.append(menu);
  return row;
}

function fpRenderAll() {
  const tree = $('#fp-tree');
  if (!tree) return;
  const rows = fp.root ? treeRows(fp.cache, fp.root, fp.expanded) : [];
  const key = treeKey(rows);
  // 只有文件内容变了、目录项没变：保持现有 DOM，避免刷新时整树闪动。
  if (key === fpTreeKey) return;
  fpTreeKey = key;
  const frag = document.createDocumentFragment();
  for (const { entry, depth } of rows) frag.appendChild(fpRow(entry, depth));
  tree.replaceChildren(frag);
}

function refreshFileTree(root = state.cwd, opts = {}) {
  if (!root) return Promise.resolve();
  if (fpRefreshing) {
    // 同一目录复用在途请求；换工作区则排队等它结束，避免两次刷新同时清缓存。
    if (root === fp.root) return fpRefreshing;
    return fpRefreshing.catch(() => {}).then(() => refreshFileTree(root, opts));
  }
  const p = fpRefreshTree(root, opts).finally(() => {
    if (fpRefreshing === p) fpRefreshing = null;
  });
  fpRefreshing = p;
  return p;
}

async function fpRefreshTree(root, { force = false } = {}) {
  const seq = ++fpRefreshSeq;
  const changed = root !== fp.root;
  fp.root = root;
  if (changed) {
    fp.cache.clear();
    fp.expanded = new Set([root]);
  } else if (force) {
    // 手动刷新与新产物：目录结果是缓存的，不清掉就永远拿到旧列表。
    fp.cache.clear();
  }
  $('#fp-root').textContent = shortPath(root);
  $('#fp-root').title = '复制完整路径：' + root;
  // 先清脏再拉：拉取期间又来的变更会重新置脏，下次触发还会再刷。
  const wasDirty = fpTreeDirty;
  fpTreeDirty = false;
  try {
    await fpLoad(root);
    // 已展开的子目录同样要重取，否则刷新后它们会变成空节点。
    if (force) await Promise.all([...fp.expanded].map((d) => fpLoad(d).catch(() => {})));
  } catch (err) {
    fpTreeDirty = fpTreeDirty || wasDirty;
    throw err;
  }
  if (seq !== fpRefreshSeq) return;
  const tree = $('#fp-tree');
  const top = tree ? tree.scrollTop : 0;
  fpRenderAll();
  if (tree) tree.scrollTop = top;
  fpLastLoadAt = Date.now();
}

/* 切回文件页 / 窗口重新聚焦时调用：先出缓存，再按需在后台刷新。
 * 调用方不 await，pane 与 tab 高亮当帧就能画出来。 */
const FP_REVALIDATE_MS = 10000;
function revalidateFileTree() {
  if (!state.cwd) return Promise.resolve();
  const rootChanged = fp.root !== state.cwd;
  const stale = Date.now() - fpLastLoadAt > FP_REVALIDATE_MS;
  if (!rootChanged && !fpTreeDirty && !stale) return Promise.resolve();
  return refreshFileTree(state.cwd, { force: true }).catch(() => {});
}

async function toggleFilePanel() {
  if (fp.open) { setFilePanel(false); return; }
  if (!state.cwd) { toast('先在左侧选一个工作区'); return; }
  setFilePanel(true);
}

function openFilePanel({ persist = !isPhoneLandscape() } = {}) {
  // 横屏「对话」Tab 不依赖工作区；没有 cwd 也允许只为输入区打开右栏。
  if (!state.cwd && !fpTabById('chat')) return false;
  fpSeedTabs();
  const panel = $('#filepanel');
  panel.hidden = false;
  fp.open = true;
  document.body.classList.add('fp-open');
  if (persist) LS.set('fp-open', true);
  fpSyncFilesBtn();
  const tab = fpTabById(fp.active) || fp.tabs[0];
  if (tab) activateFpTab(tab.id, { persist: false });
  // 右栏关闭期间不会跟随 SSE 刷新，重新打开时补一次 Git 状态，避免「变更」数字过期。
  if (tab?.kind !== 'changes' && fpTabById('changes')) {
    refreshChanges().catch(() => {});
  }
  return true;
}

function setFilePanel(show, { persist = !isPhoneLandscape() } = {}) {
  if (show) { openFilePanel({ persist }); return; }
  // 横屏输入区在右栏：关闭面板必须等退出横屏、删除 chat Tab 之后才允许。
  if (fpTabById('chat')) return;
  const panel = $('#filepanel');
  panel.hidden = true;
  fp.open = false;
  document.body.classList.remove('fp-open');
  if (persist) LS.set('fp-open', false);
  if (fp.full) setFpFull(false);
  fpSyncFilesBtn();
}

/* 右栏开关：开合换图标（关闭窄条在右，打开用左栏镜像），不再靠换色表达。 */
function fpSyncFilesBtn() {
  const btn = $('#btn-files');
  if (!btn) return;
  btn.innerHTML = panelIcon(fp.open);
  btn.setAttribute('aria-pressed', fp.open ? 'true' : 'false');
  btn.classList.toggle('active', fp.open);
}

function initFileTree() {
  function bindPreviewFileActions(id, kind) {
    const button = $('#' + id);
    button?.addEventListener('click', (e) => {
      const tab = activeConvoTab();
      if (tab?.kind !== kind) return;
      e.preventDefault();
      e.stopPropagation();
      openFpFileActions(button, tab);
    });
  }
  bindPreviewFileActions('fp-diff-menu', 'diff');
  bindPreviewFileActions('fp-view-menu', 'view');

  $('#fp-tree').addEventListener('click', async (e) => {
    const menu = e.target.closest('.fp-menu-btn');
    if (menu) {
      e.stopPropagation();
      const menuRow = menu.closest('.fp-row');
      if (!menuRow) return;
      const rect = menu.getBoundingClientRect();
      menu.setAttribute('aria-expanded', 'true');
      openCtxMenu(rect.left, rect.bottom + 4, menuRow.dataset.type === 'dir'
        ? dirMenuItems(menuRow.dataset.path)
        : fileMenuItems(menuRow.dataset.path));
      return;
    }
    const row = e.target.closest('.fp-row');
    if (!row) return;
    const p = row.dataset.path;
    if (row.dataset.type === 'dir') {
      const depth = Number(row.dataset.depth) || 0;
      const open = !fp.expanded.has(p);
      if (open) fp.expanded.add(p);
      else fp.expanded.delete(p);
      row.setAttribute('aria-expanded', open ? 'true' : 'false');
      row.querySelector('.fp-caret')?.classList.toggle('open', open);
      const dirIcon = row.querySelector('.fp-icon-dir');
      if (dirIcon) dirIcon.innerHTML = folderIcon(open);
      if (!open) {
        // 收起只移除这段子树（连续兄弟节点），不重建其它行。
        let el = row.nextElementSibling;
        while (el && Number(el.dataset.depth) > depth) {
          const next = el.nextElementSibling;
          el.remove();
          el = next;
        }
        fpTreeKey = treeKey(treeRows(fp.cache, fp.root, fp.expanded));
        return;
      }
      try {
        await fpLoad(p);
      } catch (err) {
        toast(err.message || '读取目录失败');
        return;
      }
      // 等待期间又收起、或整树已被刷新换成新行：放弃插入。
      if (!fp.expanded.has(p) || !row.isConnected) return;
      const frag = document.createDocumentFragment();
      for (const { entry, depth: d } of treeRows(fp.cache, p, fp.expanded, depth + 1)) {
        frag.appendChild(fpRow(entry, d));
      }
      row.after(frag);
      fpTreeKey = treeKey(treeRows(fp.cache, fp.root, fp.expanded));
      return;
    }
    // 单击文本文件直接在右栏查看；Shift+单击保留原来的「插入 @ 提及」。
    if (e.shiftKey) insertMention(relToRoot(p));
    else openFileViewTab(p);
  });

  $('#fp-tree').addEventListener('contextmenu', (e) => {
    const row = e.target.closest('.fp-row');
    if (!row) return;
    e.preventDefault();
    openCtxMenuAtEvent(e, row, row.dataset.type === 'dir'
      ? dirMenuItems(row.dataset.path, false, { terminal: true })
      : fileMenuItems(row.dataset.path, { terminal: true }));
  });

  $('#messages').addEventListener('contextmenu', (e) => {
    const selected = conversationSelectionAt(e);
    if (selected) {
      e.preventDefault();
      hideQuotePop();
      openCtxMenuAtEvent(e, e.target, selectionMenuItems(selected.snapshot, {
        copy: (text) => copyConversationSelection(selected, text),
        quote: (text) => applyQuote(text),
      }));
      return;
    }
    const link = e.target.closest('a.fileref, a.artifact-ref, .fileref-openers');
    if (link && link.dataset.path) {
      e.preventDefault();
      openCtxMenuAtEvent(e, link, fileMenuItems(link.dataset.path));
      return;
    }
    const row = e.target.closest('.file-row[data-path]');
    if (!row || !row.dataset.path) return;
    e.preventDefault();
    const abs = row.dataset.path.startsWith('/') ? row.dataset.path : `${state.cwd}/${row.dataset.path}`;
    openCtxMenuAtEvent(e, row, fileMenuItems(abs));
  });

  const strip = $('#fp-tabstrip');
  strip?.addEventListener('click', (e) => {
    const label = e.target.closest('[data-activate]');
    if (!label) return;
    activateFpTab(label.dataset.activate, { focus: true });
  });
  strip?.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    if (!fp.tabs.length) return;
    e.preventDefault();
    const i = Math.max(0, fp.tabs.findIndex((t) => t.id === fp.active));
    const n = (i + (e.key === 'ArrowRight' ? 1 : -1) + fp.tabs.length) % fp.tabs.length;
    activateFpTab(fp.tabs[n].id, { focus: true });
  });

  const activateChange = (row) => {
    if (row.classList.contains('git-chg')) openDiffTab(row.dataset.path, row.dataset.side);
    else openFileRef(row.dataset.path, 1);
  };
  const absOfChange = (rel) => `${String(state.cwd || '').replace(/\/+$/, '')}/${rel}`;
  $('#fp-changes').addEventListener('click', (e) => {
    const row = e.target.closest('.chg[data-path]');
    if (row) activateChange(row);
  });
  $('#fp-changes').addEventListener('contextmenu', (e) => {
    const row = e.target.closest('.chg[data-path]');
    if (!row) return;
    e.preventDefault();
    if (row.classList.contains('git-chg')) {
      openCtxMenuAtEvent(e, row, [
        { label: '查看改动', action: () => openDiffTab(row.dataset.path, row.dataset.side) },
        { sep: true },
        ...fileMenuItems(absOfChange(row.dataset.path)),
      ]);
    } else {
      openCtxMenuAtEvent(e, row, fileMenuItems(row.dataset.path));
    }
  });
  $('#fp-changes').addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const row = e.target.closest('.chg[data-path]');
    if (!row) return;
    e.preventDefault();
    activateChange(row);
  });

  $('#fp-diff-sides')?.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-side]');
    const tab = activeConvoTab();
    if (!btn || !tab || tab.kind !== 'diff' || btn.dataset.side === diffView.side) return;
    tab.side = btn.dataset.side;
    diffView.side = tab.side;
    setDiffSideUI();
    if (diffView.file) loadDiff(diffView.file, tab).catch(() => {});
  });
  $('#fp-full')?.addEventListener('click', () => setFpFull(!fp.full));
  window.addEventListener('focus', () => {
    if (convoView.mode === 'file') refreshActiveConvoTab().catch(() => {});
    if (!fp.open) return;
    const kind = fpActiveTab()?.kind;
    if (kind === 'files') revalidateFileTree();
    else if (kind === 'changes') refreshActiveFpTab().catch(() => {});
  });

  $('#messages').addEventListener('toggle', (e) => {
    const d = e.target.closest?.('details.out-fold[data-out-id]');
    if (d) openState.set('out:' + d.dataset.outId, d.open);
  }, true);

  document.addEventListener('contextmenu', (e) => {
    if (useNativeContextMenu(e.pointerType, window.matchMedia('(pointer: coarse)').matches)) {
      e.stopPropagation();
      return;
    }
    e.preventDefault();
    hideCtxMenu();
  }, true);
  document.addEventListener('click', (e) => {
    if (!e.target.closest('#ctx-menu')) hideCtxMenu();
  });
  // 主图标直接外部打开；箭头只弹同源的打开方式菜单。
  document.addEventListener('click', (e) => {
    const openBtn = e.target.closest('.fileref-open');
    if (openBtn && openBtn.dataset.path) {
      e.preventDefault();
      e.stopPropagation();
      openWith(openBtn.dataset.path, currentOpener(openBtn.dataset.path), Number(openBtn.dataset.line) || 1);
      return;
    }
    const editorBtn = e.target.closest('.fileref-editor');
    if (editorBtn && editorBtn.dataset.path) {
      e.preventDefault();
      e.stopPropagation();
      hideCtxMenu();
      const rect = editorBtn.getBoundingClientRect();
      editorBtn.setAttribute('aria-expanded', 'true');
      openCtxMenu(rect.left, rect.bottom + 4, editorMenuItems(editorBtn.dataset.path, Number(editorBtn.dataset.line) || 1));
      return;
    }
    const btn = e.target.closest('.artifact-openwith');
    if (!btn || !btn.dataset.path) return;
    e.preventDefault();
    e.stopPropagation();
    hideCtxMenu();
    const rect = btn.getBoundingClientRect();
    btn.setAttribute('aria-expanded', 'true');
    openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(btn.dataset.path));
  });
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') hideCtxMenu();
  });
  window.addEventListener('resize', hideCtxMenu);
  window.addEventListener('blur', hideCtxMenu);
}

/* --------------------------------------------------------- sidebar capsule */

function setSidebarCollapsed(collapsed) {
  document.body.classList.toggle('side-collapsed', collapsed);
  $('#capsule').hidden = !collapsed;
  LS.set('side-collapsed', collapsed);
}

function initSidebarCollapse() {
  const collapsed = LS.get('side-collapsed', false) && window.innerWidth > 820;
  setSidebarCollapsed(collapsed);
  window.addEventListener('resize', () => {
    // 横屏时侧栏是抽屉；不要在这里把用户的 side-collapsed 偏好写成 false。
    if (isPhoneLandscape()) return;
    if (window.innerWidth <= 820 && document.body.classList.contains('side-collapsed')) {
      setSidebarCollapsed(false);
    }
  });
}

/* --------------------------------------------------------- 可调栏宽 */

const WIDTHS = {
  side: { key: 'side-w', css: '--side-w', def: 288, min: 240, max: 460 },
  fp: { key: 'fp-w', css: '--fp-w', def: 300, min: 280, max: 560 },
};

function widthValue(kind) {
  const cfg = WIDTHS[kind];
  const v = parseFloat(getComputedStyle(document.documentElement).getPropertyValue(cfg.css));
  return Number.isFinite(v) && v > 0 ? v : cfg.def;
}

/** 三栏并排只在 GRID_MIN_W 及以上（与 style.css 的 @media (min-width: 1100px) 一致），
    并排时给会话区留至少 MAIN_MIN_W；更窄时右栏是覆盖层，不参与挤占。 */
const GRID_MIN_W = 1100;
const MAIN_MIN_W = 480;

function widthCap(kind) {
  const cfg = WIDTHS[kind];
  const vw = window.innerWidth;
  let max = Math.min(cfg.max, Math.floor(vw * 0.45));
  if (vw >= GRID_MIN_W && document.body.classList.contains('fp-open')) {
    const other = widthValue(kind === 'side' ? 'fp' : 'side');
    max = Math.min(max, vw - other - MAIN_MIN_W);
  }
  return Math.max(cfg.min, max);
}

function applyWidth(kind, width, persist = false) {
  const cfg = WIDTHS[kind];
  const v = Math.max(cfg.min, Math.min(widthCap(kind), Math.round(width)));
  document.documentElement.style.setProperty(cfg.css, `${v}px`);
  if (persist) LS.set(cfg.key, v);
  return v;
}

function attachResizer(el, kind) {
  if (!el) return;
  const cfg = WIDTHS[kind];
  let drag = null;

  const down = (e) => {
    if (e.button !== 0) return;
    drag = { x: e.clientX, w: widthValue(kind) };
    el.classList.add('dragging');
    document.body.classList.add('resizing');
    try { el.setPointerCapture(e.pointerId); } catch { /* ignore */ }
    e.preventDefault();
  };
  const move = (e) => {
    if (!drag) return;
    const dx = kind === 'side' ? e.clientX - drag.x : drag.x - e.clientX;
    applyWidth(kind, drag.w + dx);
  };
  const up = () => {
    if (!drag) return;
    drag = null;
    el.classList.remove('dragging');
    document.body.classList.remove('resizing');
    LS.set(cfg.key, Math.round(widthValue(kind)));
  };

  el.addEventListener('pointerdown', down);
  el.addEventListener('pointermove', move);
  el.addEventListener('pointerup', up);
  el.addEventListener('pointercancel', up);
  el.addEventListener('dblclick', () => { applyWidth(kind, cfg.def, true); toast('已恢复默认宽度', 1600); });
  el.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault();
      const delta = e.key === 'ArrowLeft' ? -16 : 16;
      applyWidth(kind, widthValue(kind) + (kind === 'side' ? delta : -delta), true);
    } else if (e.key === 'Home') {
      e.preventDefault();
      applyWidth(kind, cfg.def, true);
    }
  });
}

function restoreResizerWidths() {
  const s = Number(LS.get('side-w', 0));
  const f = Number(LS.get('fp-w', 0));
  if (s) applyWidth('side', s);
  if (f) applyWidth('fp', f);
}

function initResizers() {
  restoreResizerWidths();
  attachResizer($('#side-resizer'), 'side');
  attachResizer($('#fp-resizer'), 'fp');
  let timer = 0;
  window.addEventListener('resize', () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      // 视口变窄时先收起到达下限，变宽后再恢复用户原本设定的宽度。
      applyWidth('side', Number(LS.get('side-w', 0)) || widthValue('side'));
      applyWidth('fp', Number(LS.get('fp-w', 0)) || widthValue('fp'));
    }, 120);
  });
}

/* ------------------------------------------------------ 右侧栏多 Tab */

const FP_BASE_TABS = [
  { id: 'changes', kind: 'changes', title: '变更' },
  { id: 'files', kind: 'files', title: '文件' },
];

let gitCount = 0;

function fpTabById(id) {
  return fp.tabs.find((t) => t.id === id) || null;
}

function fpSeedTabs() {
  if (fp.tabs.length) return;
  fp.tabs = orderFpTabs(FP_BASE_TABS
    .filter((t) => t.kind !== 'changes' || changesTabEnabled())
    .map((t) => ({ ...t })));
  fp.active = defaultFpTab(fp.tabs, LS.get('fp-tab', ''));
}

/*
 * 服务端开关切换后让标签栏与之一致：开启时补回「变更」，关闭时连同改动页
 * 一起收起，避免留下一个没有入口的 diff 标签。
 */
function applyChangesTabSetting({ restore = false } = {}) {
  const on = changesTabEnabled();
  const hasChanges = !!fpTabById('changes');
  if (on) {
    if (hasChanges) return;
    fp.tabs = orderFpTabs([...fp.tabs, { id: 'changes', kind: 'changes', title: '变更' }]);
    if (restore && LS.get('fp-tab') === 'changes') {
      fp.active = 'changes';
      showFpPane('changes');
      if (fp.open) activateFpTab('changes', { persist: false });
    }
    fpRenderTabs();
    return;
  }
  const hadDiff = convoTabs.list.some((t) => t.kind === 'diff');
  if (!hasChanges && !hadDiff) return;
  gitChanges.data = null;
  gitChanges.seq++;
  if (hadDiff) dropDiffTabs();
  const active = fpActiveTab();
  fp.tabs = orderFpTabs(fp.tabs.filter((t) => t.kind !== 'changes'));
  if (active && active.kind === 'changes') {
    fp.active = fpTabById('files') ? 'files' : (fp.tabs[0]?.id || '');
  }
  if (LS.get('fp-tab') === 'changes') LS.set('fp-tab', 'files');
  if (!fp.tabs.length) {
    fpRenderTabs();
    if (fp.open) setFilePanel(false);
    return;
  }
  fpRenderTabs();
  if (fp.open) {
    const tab = fpActiveTab();
    if (tab) activateFpTab(tab.id, { persist: false });
  }
}

function fpRefreshTitle() {
  const btn = $('#fp-refresh');
  if (!btn) return;
  const tab = fpTabById(fp.active);
  btn.title = tab?.kind === 'changes' ? '刷新变更'
    : tab?.kind === 'chat' ? '对话'
      : '刷新文件';
}

function fpRenderTabs() {
  const strip = $('#fp-tabstrip');
  if (!strip) return;
  strip.innerHTML = fp.tabs.map((t) => tabHtml(t, {
    active: t.id === fp.active,
    count: t.kind === 'changes' ? (gitCount || 0) : 0,
  })).join('');
  strip.querySelector('.fp-tab.active')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  fpSyncChrome();
}

const FP_EXPAND_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9.5 4.5h-4a1 1 0 0 0-1 1v4M14.5 4.5h4a1 1 0 0 1 1 1v4M9.5 19.5h-4a1 1 0 0 1-1-1v-4M14.5 19.5h4a1 1 0 0 0 1-1v-4"/></svg>';
const FP_COMPRESS_SVG = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9.5 4.5v4a1 1 0 0 1-1 1h-4M14.5 4.5v4a1 1 0 0 0 1 1h4M9.5 19.5v-4a1 1 0 0 0-1-1h-4M14.5 19.5v-4a1 1 0 0 1 1-1h4"/></svg>';

function fpSyncChrome() {
  fpRefreshTitle();
  const folder = $('#fp-folder');
  if (folder) folder.innerHTML = folderIcon(true);
  const btn = $('#fp-full');
  if (!btn) return;
  btn.innerHTML = fp.full ? FP_COMPRESS_SVG : FP_EXPAND_SVG;
  btn.title = fp.full ? '恢复窗口' : '全屏';
  btn.setAttribute('aria-label', fp.full ? '恢复窗口' : '全屏');
  btn.setAttribute('aria-pressed', fp.full ? 'true' : 'false');
}

function setFpFull(on) {
  fp.full = !!on;
  document.body.classList.toggle('fp-full', fp.full);
  fpSyncChrome();
}

function fpActiveTab() {
  return fpTabById(fp.active);
}

async function refreshActiveFpTab() {
  const tab = fpActiveTab();
  if (!tab || tab.kind === 'chat') return;
  if (tab.kind === 'files') await refreshFileTree(state.cwd, { force: true });
  else if (tab.kind === 'changes') await refreshChanges();
}

/* 当前停在文件预览 / 改动预览时的刷新（窗口重新获得焦点调用）。 */
async function refreshActiveConvoTab() {
  const tab = activeConvoTab();
  if (!tab) return;
  if (tab.kind === 'view') { await revalidateFileViewTab(tab); return; }
  // 改动预览：先刷新工作区状态，文件可能已经被提交/撤销；数据变了再重取 diff。
  await refreshChanges();
  const alive = convoTabById(tab.id);
  if (alive && activeConvoTab() === alive) await loadDiffTab(alive);
}

function showFpPane(kind) {
  const files = $('#fp-pane-files');
  const changes = $('#fp-pane-changes');
  const chat = $('#fp-pane-chat');
  if (files) files.hidden = kind !== 'files';
  if (changes) changes.hidden = kind !== 'changes';
  if (chat) chat.hidden = kind !== 'chat';
  document.body.classList.toggle('fp-chat', kind === 'chat');
}

/* 刷新页面时先把上次的侧栏折叠、面板开合、标签和宽度摆回来，不必等 boot 的接口返回。 */
function restoreUiShell() {
  fpSeedTabs();
  const tab = fpTabById(fp.active) || fp.tabs[0];
  if (tab) {
    fp.active = tab.id;
    showFpPane(tab.kind);
  }
  setSidebarCollapsed(LS.get('side-collapsed', false) && window.innerWidth > 820);
  if (LS.get('fp-open', false)) {
    $('#filepanel').hidden = false;
    fp.open = true;
    document.body.classList.add('fp-open');
    fpSyncFilesBtn();
  }
  restoreResizerWidths();
  fpRenderTabs();
}

function activateFpTab(id, { persist = true, focus = false } = {}) {
  const tab = fpTabById(id);
  if (!tab) return;
  fp.active = tab.id;
  showFpPane(tab.kind);
  fpRenderTabs();
  if (persist && tab.kind !== 'chat') LS.set('fp-tab', tab.id);
  if (focus) $('#fp-tabstrip .fp-tab.active .fp-tab-label')?.focus?.();
  let work;
  if (tab.kind === 'files') {
    // 缓存树当帧就画，取数放到后台（脏 / 根变化 / 超过 10s 才真正刷新）。
    work = revalidateFileTree();
  } else if (tab.kind === 'changes') {
    work = refreshChanges();
  } else if (tab.kind === 'chat') {
    // 输入区已经在 pane 里；对话 Tab 不取数，也不允许全屏。
    if (fp.full) setFpFull(false);
    work = null;
  }
  Promise.resolve(work).catch(() => {});
}

/* ------------------------------------------------ 手机横屏：右栏对话 Tab */

function ensureChatTab() {
  // 先确保文件 / 变更两个基础 Tab 在，再把对话插到最前；
  // 否则 fpSeedTabs 看到数组非空会直接返回，右栏只剩一个对话 Tab。
  fpSeedTabs();
  if (fpTabById('chat')) return;
  fp.tabs = orderFpTabs([{ id: 'chat', kind: 'chat', title: '对话' }, ...fp.tabs]);
}

function removeChatTab() {
  fp.tabs = orderFpTabs(fp.tabs.filter((t) => t.kind !== 'chat'));
  if (fp.active === 'chat') fp.active = defaultFpTab(fp.tabs, '');
}

function closeComposerPopovers() {
  hideCtxMenu();
  closeTaskMenu({ focus: false });
  for (const dd of [state.ddModel, state.ddEffort, state.ddPerm, state.ddBranch, state.ddWorkspace, state.ddUsage]) {
    dd?.close?.();
  }
}

function restoreSidebarAfterLandscape() {
  // 不改用户偏好：横屏进入时只是临时移除 side-collapsed，退出时按原值摆回。
  const collapsed = LS.get('side-collapsed', false) && window.innerWidth > 820;
  document.body.classList.toggle('side-collapsed', collapsed);
  const cap = $('#capsule');
  if (cap) cap.hidden = !collapsed;
}

function afterPhoneLandscapeSwitch({ wasNearBottom, hadFocus } = {}) {
  syncTopbarHeight();
  requestAnimationFrame(() => {
    syncTopbarHeight();
    if (wasNearBottom) scrollToBottom(true);
    else updateLatest();
    if (hadFocus) {
      const input = $('#input');
      if (input && document.activeElement !== input) input.focus({ preventScroll: true });
    }
  });
  // iOS 的 orientationchange 之后尺寸还会再落一次；补一次顶栏与贴底。
  setTimeout(() => {
    syncTopbarHeight();
    if (wasNearBottom) scrollToBottom(true);
  }, 250);
}

function enterPhoneLandscape() {
  if (phoneLandscapeMode.active || !isPhoneLandscape()) return;
  const wasNearBottom = state.nearBottom;
  const hadFocus = document.activeElement === $('#input');
  phoneLandscapeMode.active = true;
  phoneLandscapeMode.wasOpen = fp.open;
  phoneLandscapeMode.prevTab = fp.active && fp.active !== 'chat' ? fp.active : '';
  closeComposerPopovers();
  if (fp.full) setFpFull(false);
  document.documentElement.dataset.layout = 'phone-landscape';
  ensureChatTab();
  const host = $('#fp-pane-chat');
  const wrap = $('#composer-wrap');
  if (host && wrap && wrap.parentElement !== host) host.appendChild(wrap);
  showSidebar(false);
  document.body.classList.remove('side-collapsed');
  const capsule = $('#capsule');
  if (capsule) capsule.hidden = true;
  // 先让 chat 成为激活 Tab，再打开面板：openFilePanel 内部的 activateFpTab
  // 就不会先去激活文件页，也不会把「用户主动切文件」误记成 wasOpen。
  fp.active = 'chat';
  openFilePanel({ persist: false });
  activateFpTab('chat', { persist: false });
  afterPhoneLandscapeSwitch({ wasNearBottom, hadFocus });
}

function exitPhoneLandscape() {
  if (!phoneLandscapeMode.active || isPhoneLandscape()) return;
  const wasNearBottom = state.nearBottom;
  const hadFocus = document.activeElement === $('#input');
  closeComposerPopovers();
  const main = $('#main');
  const wrap = $('#composer-wrap');
  if (main && wrap && wrap.parentElement !== main) main.appendChild(wrap);
  const wasChat = fp.active === 'chat';
  const prev = phoneLandscapeMode.prevTab && fpTabById(phoneLandscapeMode.prevTab)
    ? phoneLandscapeMode.prevTab
    : defaultFpTab(fp.tabs, '');
  removeChatTab();
  document.documentElement.removeAttribute('data-layout');
  phoneLandscapeMode.active = false;
  if (wasChat && prev) activateFpTab(prev, { persist: false });
  document.body.classList.remove('fp-chat');
  showSidebar(false);
  // 回到对话再转竖屏就恢复进入前的开合；正在看文件时不要把面板从脚下抽走。
  if (!phoneLandscapeMode.wasOpen && wasChat) setFilePanel(false, { persist: false });
  restoreSidebarAfterLandscape();
  afterPhoneLandscapeSwitch({ wasNearBottom, hadFocus });
}

function applyPhoneLandscape() {
  if (isPhoneLandscape()) enterPhoneLandscape();
  else exitPhoneLandscape();
}

const schedulePhoneLandscape = debounce(applyPhoneLandscape, 120);

function initPhoneLandscape() {
  if (phoneLandscapeMq.addEventListener) phoneLandscapeMq.addEventListener('change', schedulePhoneLandscape);
  else phoneLandscapeMq.addListener?.(schedulePhoneLandscape);
  window.addEventListener('orientationchange', () => {
    applyPhoneLandscape();
    requestAnimationFrame(applyPhoneLandscape);
    setTimeout(applyPhoneLandscape, 250);
    setTimeout(applyPhoneLandscape, 600);
  });
  window.addEventListener('resize', schedulePhoneLandscape);
  window.visualViewport?.addEventListener('resize', schedulePhoneLandscape);
  applyPhoneLandscape();
}

function dropDiffTabs() {
  if (!convoTabs.list.some((t) => t.kind === 'diff')) return;
  const droppedActive = activeConvoTab()?.kind === 'diff';
  convoTabs.list = convoTabs.list.filter((t) => t.kind !== 'diff');
  diffView.seq++;
  if (!droppedActive) { paintAgentTabs(); return; }
  convoView.fileId = '';
  setConvoView('chat');
}

/* 变更面板优先展示工作区的 Git 状态；不是仓库时退回本会话的写文件记录。 */
const gitChanges = { data: null, seq: 0, timer: 0 };

const GIT_MARK = {
  M: ['k-modified', '修改'],
  A: ['k-added', '新增'],
  D: ['k-deleted', '删除'],
  R: ['k-renamed', '重命名'],
  C: ['k-added', '复制'],
  T: ['k-modified', '类型变化'],
  U: ['k-modified', '冲突'],
};

function gitMark(code, file) {
  if (file?.untracked) return { cls: 'k-added', letter: 'U', text: '未跟踪' };
  if (file?.conflicted) return { cls: 'k-deleted', letter: '!', text: '冲突' };
  const [cls, text] = GIT_MARK[code] || GIT_MARK.M;
  return { cls, letter: code === ' ' || !code ? 'M' : code, text };
}

function setChangeBadge(n) {
  gitCount = Number(n) || 0;
  const badge = $('#fp-change-count');
  if (!badge) return;
  badge.textContent = String(gitCount);
  badge.hidden = gitCount === 0;
}

// 本会话文件变更由服务端按整个会话聚合（与浏览器加载/裁剪了哪些轮次无关）；
// 当前窗口里尚未落库的流式 fileChange 条目按路径覆盖合并进来。
let sessionChanges = { threadId: null, changes: null, complete: false };
let sessionChangesSeq = 0;

function liveSessionChanges() {
  return collectChanges(state.order, state.items);
}

function mergeSessionChanges(serverChanges) {
  const map = new Map();
  for (const c of serverChanges || []) if (c?.path) map.set(c.path, c);
  for (const c of liveSessionChanges()) map.set(c.path, c);
  return [...map.values()].sort((a, b) => a.path.localeCompare(b.path));
}

function currentSessionChanges() {
  const base = sessionChanges.threadId === state.threadId && Array.isArray(sessionChanges.changes)
    ? sessionChanges.changes
    : [];
  return mergeSessionChanges(base);
}

function prefetchThreadChanges(threadId, { force = false } = {}) {
  if (!threadId) return Promise.resolve();
  if (!force && sessionChanges.threadId === threadId && Array.isArray(sessionChanges.changes)) {
    return Promise.resolve();
  }
  const seq = ++sessionChangesSeq;
  return fetch(withBase('api/thread-changes?threadId=' + encodeURIComponent(threadId)), { credentials: 'same-origin' })
    .then((r) => (r.ok ? r.json() : null))
    .then((j) => {
      if (seq !== sessionChangesSeq || state.threadId !== threadId || !j?.ok) return;
      sessionChanges = { threadId, changes: j.changes || [], complete: !!j.complete };
      sessionSetCache.sig = '';
    })
    .catch(() => {});
}

function renderSessionChanges(box, emptyText = '本会话还没有文件变更') {
  const paint = (list) => {
    setChangeBadge(list.length);
    if (!list.length) {
      box.innerHTML = `<div class="fp-empty">${esc(emptyText)}</div>`;
      return;
    }
    const statusText = { completed: '完成', failed: '失败', declined: '已拒绝', inProgress: '进行中' };
    box.innerHTML = list.map((c) => {
      const info = changeKind(c.kind);
      const rel = relToRoot(c.path);
      const cut = rel.lastIndexOf('/');
      const dir = cut >= 0 ? rel.slice(0, cut + 1) : '';
      const name = cut >= 0 ? rel.slice(cut + 1) : rel;
      return `<div class="chg" data-path="${esc(c.path)}" data-side="session" role="button" tabindex="0" title="${esc(c.path)}">
        <span class="chg-kind ${info.cls}" aria-label="${info.text}">${info.letter}</span>
        <span class="chg-path"><span class="chg-dir">${esc(dir)}</span>${esc(name)}</span>
        <span class="chg-state">${esc(statusText[c.status] || '')}</span>
      </div>`;
    }).join('');
  };
  paint(currentSessionChanges());
  if (!state.threadId) return;
  prefetchThreadChanges(state.threadId, { force: true }).then(() => {
    if (box.isConnected && state.threadId) paint(currentSessionChanges());
  });
}

function gitRow(file, side) {
  const code = side === 'staged' ? file.index : file.worktree;
  const mark = gitMark(code, file);
  const cut = file.path.lastIndexOf('/');
  const dir = cut >= 0 ? file.path.slice(0, cut + 1) : '';
  const name = cut >= 0 ? file.path.slice(cut + 1) : file.path;
  const abs = `${String(state.cwd || '').replace(/\/+$/, '')}/${file.path}`;
  const touched = sessionPathSet().has(abs);
  const add = Number(side === 'staged' ? file.stagedAdditions : file.worktreeAdditions) || 0;
  const del = Number(side === 'staged' ? file.stagedDeletions : file.worktreeDeletions) || 0;
  const counts = file.binary
    ? '<span class="chg-bin">二进制</span>'
    : [
      add > 0 ? `<span class="chg-add">+${add}</span>` : '',
      del > 0 ? `<span class="chg-del">−${del}</span>` : '',
    ].filter(Boolean).join('');
  return `<div class="chg git-chg" data-path="${esc(file.path)}" data-side="${side}" role="button" tabindex="0"
      title="${esc(abs)}">
      <span class="chg-kind ${mark.cls}" aria-label="${mark.text}">${mark.letter}</span>
      <span class="chg-path"><span class="chg-dir">${esc(dir)}</span>${esc(name)}</span>
      ${touched ? '<span class="chg-dot" title="本会话改动过"></span>' : ''}
      ${counts ? `<span class="chg-counts">${counts}</span>` : ''}
    </div>`;
}

let sessionSetCache = { sig: '', set: new Set(), at: 0 };
function sessionPathSet() {
  const now = Date.now();
  const lastId = state.order.length ? state.order[state.order.length - 1] : '';
  const sig = `${sessionChanges.threadId}|${(sessionChanges.changes || []).length}|${state.order.length}|${lastId}`;
  if (sessionSetCache.sig === sig && now - sessionSetCache.at < 500) return sessionSetCache.set;
  const set = new Set(currentSessionChanges().map((c) => c.path));
  sessionSetCache = { sig, set, at: now };
  return set;
}

function renderGitChanges(box, data) {
  const files = data.files || [];
  const head = $('#fp-git-head');
  const branch = $('#fp-branch');
  const sync = $('#fp-sync');
  if (head) head.hidden = false;
  if (branch) {
    branch.textContent = data.branch || 'HEAD';
    branch.title = data.detached ? '游离 HEAD' : `当前分支：${data.branch || 'HEAD'}`;
    branch.classList.toggle('detached', !!data.detached);
  }
  if (sync) {
    const bits = [];
    if (data.ahead) bits.push(`↑${data.ahead}`);
    if (data.behind) bits.push(`↓${data.behind}`);
    sync.textContent = bits.length ? bits.join(' ') : (data.upstream ? '已同步' : '未设上游');
    sync.title = data.upstream ? `跟踪 ${data.upstream}` : '没有设置上游分支';
  }
  setChangeBadge(files.length);
  if (!files.length) {
    box.innerHTML = '<div class="fp-empty">工作区干净，没有未提交的改动</div>';
    return;
  }
  const conflicts = files.filter((f) => f.conflicted);
  const staged = files.filter((f) => !f.conflicted && f.index !== ' ' && f.index !== '?');
  const unstaged = files.filter((f) => !f.conflicted && !f.untracked && f.worktree !== ' ' && f.worktree !== '?');
  const untracked = files.filter((f) => f.untracked);
  const section = (title, list, side) => (list.length
    ? `<div class="chg-group"><span>${title}</span><span class="chg-group-n">${list.length}</span></div>${list.map((f) => gitRow(f, side)).join('')}`
    : '');
  box.innerHTML = [
    section('冲突', conflicts, 'worktree'),
    section('已暂存的更改', staged, 'staged'),
    section('更改', unstaged, 'worktree'),
    section('未跟踪', untracked, 'worktree'),
    data.truncated ? '<div class="fp-empty">变更太多，只显示前 2000 个文件</div>' : '',
  ].join('');
}

function renderChanges() {
  const box = $('#fp-changes');
  if (!box) return;
  const data = gitChanges.data;
  const head = $('#fp-git-head');
  const hint = $('#fp-changes-hint');
  if (!data) {
    if (head) head.hidden = true;
    box.innerHTML = '<div class="fp-empty">正在读取 Git 变更…</div>';
    return;
  }
  if (!data.ok) {
    if (head) head.hidden = true;
    if (hint) hint.textContent = 'Git 变更不可用';
    setChangeBadge(0);
    box.innerHTML = `<div class="fp-empty">${esc(data.error?.message || '读取 Git 变更失败')}</div>`;
    return;
  }
  if (data.repo === false) {
    if (head) head.hidden = true;
    if (hint) hint.textContent = '当前工作区不是 Git 仓库，显示本会话写入的文件';
    renderSessionChanges(box);
    return;
  }
  if (hint) hint.textContent = '点击文件查看改动，右键更多操作';
  renderGitChanges(box, data);
}

async function refreshChanges() {
  if (!state.cwd) {
    gitChanges.data = { ok: true, repo: false, files: [] };
    renderChanges();
    return;
  }
  const seq = ++gitChanges.seq;
  if (!gitChanges.data) renderChanges();
  try {
    const j = await api('/api/git/status?cwd=' + encodeURIComponent(state.cwd));
    if (seq !== gitChanges.seq) return;
    gitChanges.data = j;
  } catch (err) {
    if (seq !== gitChanges.seq) return;
    gitChanges.data = { ok: false, error: { message: err.message || '读取 Git 变更失败' } };
  }
  renderChanges();
}

const scheduleChangesRefresh = debounce(async () => {
  const hasDiff = convoTabs.list.some((t) => t.kind === 'diff');
  if (!fp.open && !hasDiff) return;
  if (!fpTabById('changes') && !hasDiff) return;
  try {
    await refreshChanges();
    // 改动预览在会话区标签里：当前正看着它就直接重载。
    const tab = activeConvoTab();
    if (tab?.kind === 'diff') await loadDiffTab(tab);
  } catch {}
}, 400);

// 「文件」页的目录列表带缓存，SSE 的 fileChange / 回合结束不会自动让它变旧为新。
// 面板开着且正看文件页时即时重取；否则先记脏，等切回文件页再拉。
let fpTreeDirty = false;
const scheduleFilesRefresh = debounce(() => {
  // 有变更要拉：先记脏（刷新成功才清），切页时若撞上在途请求也不会丢这次更新。
  fpTreeDirty = true;
  if (!fp.open || fpActiveTab()?.kind !== 'files') return;
  refreshFileTree(state.cwd, { force: true }).catch(() => {});
}, 800);

/* ------------------------------------------------------------- Git 分支 */

// 会话开始前可选分支；开始后只显示当前分支。AI 在回合里自行 checkout 时，
// 回合结束后刷新这里，保证显示与实际仓库一致。
const branchState = { repo: false, current: '', detached: false, branches: [], seq: 0 };

async function refreshBranch() {
  const cwd = state.cwd;
  if (!cwd) {
    branchState.repo = false;
    paintBranch();
    return;
  }
  const seq = ++branchState.seq;
  const j = await api('/api/git/branches?cwd=' + encodeURIComponent(cwd));
  if (seq !== branchState.seq || cwd !== state.cwd) return;
  if (!j || !j.ok) {
    branchState.repo = false;
  } else {
    branchState.repo = j.repo !== false;
    branchState.current = j.branch || '';
    branchState.detached = !!j.detached;
    branchState.branches = Array.isArray(j.branches) ? j.branches : [];
  }
  paintBranch();
}

/** 分支行同时容纳分支选择与会话统计：任一有内容就显示整行。 */
function updateMetaRow() {
  const bar = $('#branch-bar');
  if (!bar) return;
  const hasBranch = !!(state.cwd && branchState.repo);
  const hasWorkspace = ['#dd-workspace', '#ws-ro'].some((sel) => {
    const el = bar.querySelector(sel);
    return !!el && !el.hidden;
  });
  // 团队和轮次是 .stat-pill，用量是 dd 宿主，分别按自身 hidden 状态判断。
  const hasStats = ['#stat-team', '#stat-turns', '#stat-usage'].some((sel) => {
    const el = bar.querySelector(sel);
    return !!el && !el.hidden;
  });
  bar.hidden = !(hasBranch || hasWorkspace || hasStats);
}

/* 新会话的分支行最左侧：工作区下拉；会话开始（或首条消息发送中）后只读。 */
function paintWorkspacePick() {
  const picker = $('#dd-workspace');
  const ro = $('#ws-ro');
  if (!picker || !ro) return;
  const canPick = !state.threadId && !state.running;
  const show = !!state.cwd && (canPick || branchState.repo);
  picker.hidden = !(show && canPick);
  ro.hidden = !(show && !canPick);
  if (!show) return;
  if (canPick) {
    state.ddWorkspace?.setOptions(
      workspaceChoices(state.workspaces, state.cwd, state.hidden),
      state.cwd,
    );
    return;
  }
  const name = $('#ws-ro-name');
  if (name) name.textContent = baseName(state.cwd);
  ro.title = '当前工作区：' + state.cwd;
}

function paintBranch() {
  const bar = $('#branch-bar');
  if (!bar) return;
  paintWorkspacePick();
  const show = !!state.cwd && branchState.repo;
  if (!show) {
    const picker = $('#dd-branch');
    const ro = $('#branch-ro');
    if (picker) picker.hidden = true;
    if (ro) ro.hidden = true;
    updateMetaRow();
    return;
  }
  const canPick = !state.threadId && branchState.branches.length > 0;
  const picker = $('#dd-branch');
  const ro = $('#branch-ro');
  if (picker) picker.hidden = !canPick;
  if (ro) ro.hidden = canPick;
  if (canPick) {
    const opts = branchState.branches.map((b) => ({
      value: b.name,
      label: b.name,
      desc: b.current ? '当前分支' : (b.upstream ? `跟踪 ${b.upstream}` : ''),
    }));
    let preferred = branchState.current;
    if (branchState.detached) {
      opts.unshift({ value: '', label: `游离 HEAD · ${branchState.current}`, desc: '当前不在任何分支上，选择后切过去' });
      preferred = '';
    }
    state.ddBranch?.setOptions(opts, preferred);
    updateMetaRow();
    return;
  }
  const name = branchState.current || '未提交';
  const text = $('#branch-ro-name');
  if (text) text.textContent = branchState.detached ? `游离 HEAD · ${name}` : name;
  if (ro) ro.title = branchState.detached ? '当前处于游离 HEAD，不指向任何分支' : `当前分支：${name}`;
  updateMetaRow();
}

function selectComposerWorkspace(p) {
  if (!p || p === state.cwd || state.threadId || state.running) return;
  setCwd(p);
  state.expanded[p] = true;
  LS.set('ws-expanded', state.expanded);
  schedulePaintWorkspaces();
  paintBranch();
}

async function checkoutBranch(name) {
  if (!name || !state.cwd) return;
  try {
    const j = await api('/api/git/checkout?cwd=' + encodeURIComponent(state.cwd), { branch: name });
    if (!j.ok) throw new Error(j.error?.message || '切换分支失败');
    branchState.current = j.branch || name;
    branchState.detached = !!j.detached;
    toast(`已切换到分支 ${branchState.current}`, 3200);
    if (changesTabEnabled()) {
      refreshChanges().catch(() => {});
      scheduleChangesRefresh();
    }
    if (fp.open) initFileTree();
  } catch (err) {
    toast(err.message || '切换分支失败', 6000);
  }
  refreshBranch();
}

/* ------------------------------------------------------------- 改动查看器 */

const diffView = { tabId: '', file: null, side: 'worktree', seq: 0 };

function diffSides(file) {
  if (!file) return { staged: false, worktree: true };
  if (file.untracked) return { staged: false, worktree: true };
  return {
    staged: file.index !== ' ' && file.index !== '?',
    worktree: file.worktree !== ' ' && file.worktree !== '?',
  };
}

function diffMark(file) {
  return gitMark(diffView.side === 'staged' ? file.index : file.worktree, file);
}

function renderDiffHead(file) {
  const kind = $('#fp-diff-kind');
  if (!file) {
    if (kind) kind.hidden = true;
    const sub = $('#fp-diff-sub');
    if (sub) sub.textContent = '这项改动已不在工作区变更里';
    return;
  }
  const mark = diffMark(file);
  if (kind) {
    kind.hidden = false;
    kind.className = `chg-kind ${mark.cls}`;
    kind.textContent = mark.letter;
    kind.setAttribute('aria-label', mark.text);
  }
  const sub = $('#fp-diff-sub');
  if (!sub) return;
  const bits = [mark.text];
  if (file.binary) {
    bits.push('二进制');
  } else {
    const add = Number(diffView.side === 'staged' ? file.stagedAdditions : file.worktreeAdditions) || 0;
    const del = Number(diffView.side === 'staged' ? file.stagedDeletions : file.worktreeDeletions) || 0;
    bits.push(`+${add}`, `−${del}`);
  }
  if (file.oldPath) bits.push(`原路径 ${file.oldPath}`);
  sub.textContent = bits.join(' · ');
}

function setDiffSideUI() {
  $$('#fp-diff-sides button').forEach((btn) => {
    btn.classList.toggle('active', btn.dataset.side === diffView.side);
  });
  if (diffView.file) renderDiffHead(diffView.file);
}

/* 把 diff 当普通标签页打开；同一文件重复点击只聚焦已有标签。 */
/* ------------------------------------------------------ 文件预览 Tab */

const MD_EXTS = new Set(['md', 'markdown', 'mdx']);
let viewSeq = 0;

function fileBaseName(p) {
  const s = String(p || '');
  return s.slice(s.lastIndexOf('/') + 1) || s;
}

function isMarkdownFile(p) {
  const base = String(p || '').toLowerCase();
  const ext = base.includes('.') ? base.slice(base.lastIndexOf('.') + 1) : '';
  return MD_EXTS.has(ext);
}

function fileExt(p) {
  const base = String(p || '').toLowerCase();
  return base.includes('.') ? base.slice(base.lastIndexOf('.') + 1) : '';
}

function isImageFile(p) {
  return IMAGE_EXTS.has(fileExt(p));
}

function openFileViewTab(absPath, line = null) {
  if (!absPath) return;
  const id = 'view:' + absPath;
  let tab = convoTabById(id);
  if (!tab) {
    tab = { id, kind: 'view', title: fileBaseName(absPath), path: absPath };
    convoTabs.list.push(tab);
  }
  tab._line = Number(line) > 0 ? Number(line) : null;
  activateConvoTab(tab.id);
}

/** 打开并激活一个会话区文件标签（文件预览或改动预览）。 */
function activateConvoTab(id, { focus = false } = {}) {
  const tab = convoTabById(id);
  if (!tab) return;
  convoView.fileId = tab.id;
  setConvoView('file');
  if (focus) $(`#agent-tabs .agent-tab-file[data-id="${cssEsc(tab.id)}"] .agent-tab-label`)?.focus?.();
  if (tab.kind === 'diff') {
    loadDiffTab(tab).catch(() => {});
    return;
  }
  loadFileViewTab(tab).catch(() => {});
  // 缓存超过 10 秒：先显示旧内容，再在后台重读（同文件树 revalidate 的思路）。
  if (tab._text != null && Date.now() - (tab._loadedAt || 0) > 10000) revalidateFileViewTab(tab).catch(() => {});
}

/** 关闭会话区文件标签：关的是当前标签就选邻居，没有邻居回「会话」。 */
function closeConvoTab(id) {
  const i = convoTabs.list.findIndex((t) => t.id === id);
  if (i < 0) return;
  const [removed] = convoTabs.list.splice(i, 1);
  if (removed.kind === 'diff' && diffView.tabId === removed.id) diffView.seq++;
  const wasActive = convoView.mode === 'file' && convoView.fileId === id;
  if (!wasActive) { paintAgentTabs(); return; }
  const next = convoTabAfterClose(convoTabs.list, i);
  if (next) { activateConvoTab(next); return; }
  convoView.fileId = '';
  setConvoView('chat');
}

function highlightEditorLine(ed, line) {
  const n = Number(line);
  if (ed) {
    ed.operation(() => {
      ed.eachLine((h) => ed.removeLineClass(h, 'background', 'fp-line-target'));
      if (!Number.isFinite(n) || n < 1) return;
      const target = Math.min(n, ed.lineCount()) - 1;
      if (target < 0) return;
      ed.addLineClass(target, 'background', 'fp-line-target');
      ed.setCursor({ line: target, ch: 0 });
      ed.scrollIntoView({ line: target, ch: 0 }, 80);
    });
  }
  if (!ed || !Number.isFinite(n) || n < 1) return;
  const target = Math.min(n, ed.lineCount()) - 1;
  if (target < 0) return;
  requestAnimationFrame(() => ed.scrollIntoView({ line: target, ch: 0 }, 80));
}

function locateFallbackLine(body, line) {
  const n = Number(line);
  if (!body || !Number.isFinite(n) || n < 1) return;
  const pre = body.querySelector('.fp-file-src');
  if (!pre) return;
  const total = pre.textContent.split('\n').length;
  if (n > total) return;
  const sr = body.getBoundingClientRect();
  const pr = pre.getBoundingClientRect();
  const lineHeight = pr.height / Math.max(1, total);
  body.scrollTop = Math.max(0, pr.top - sr.top + body.scrollTop + (n - 1) * lineHeight - sr.height * 0.35);
}

/* 超过这个体量的文件不开 CodeMirror：逐行高亮和行号会拖慢右栏。 */
const MAX_HIGHLIGHT_CHARS = 400000;
const MAX_HIGHLIGHT_LINES = 15000;
let viewRenderSeq = 0;

function renderFileViewBody(tab, text) {
  const body = $('#fp-view-body');
  if (!body) return;
  const seq = ++viewRenderSeq;
  const md = isMarkdownFile(tab.path);
  const mdSource = md && (tab.raw || !!tab._line);
  const mode = $('#fp-view-mode');
  if (mode) {
    mode.hidden = !md;
    mode.textContent = mdSource ? '预览' : '源码';
  }
  if (isImageFile(tab.path)) {
    body.classList.remove('has-cm', 'has-src', 'has-md2x');
    body.innerHTML = '';
    const img = document.createElement('img');
    img.className = 'fp-file-img';
    img.alt = '';
    img.title = '点击全屏预览（可双指缩放）';
    img.src = withBase('/api/image?path=' + encodeURIComponent(tab.path));
    // 右栏太窄，点击直接进全屏预览，复用 lightbox 的缩放手势
    img.addEventListener('click', () => openLightbox(img.src));
    img.addEventListener('error', () => {
      // 图片被删除 / 工作区外 / 超限时右栏只会静默破图，这里补错误页与「打开方式」。
      if (seq !== viewRenderSeq) return;
      body.classList.remove('has-cm', 'has-src', 'has-md2x');
      body.innerHTML = fileViewErrorHtml('图片无法预览', tab.path);
      markUnpreviewable(tab.path);
    }, { once: true });
    body.appendChild(img);
    return;
  }
  if (md && !mdSource) {
    body.classList.remove('has-cm', 'has-src', 'has-md2x');
    const preview = renderMarkdownPreview(text, {
      fromPath: tab.path,
      roots: workspaceRoots(),
      imageURL: (path) => withBase('/api/image?path=' + encodeURIComponent(path)),
    });
    body.innerHTML = `<div class="md fp-file-md">${preview}</div>`;
    highlightRenderedCode(body);
    // 先出基础渲染，md2x 成功再升级 iframe；失败就停在上面这版。
    upgradeToMd2x(tab, body, seq).catch(() => {});
    return;
  }
  const tooBig = text.length > MAX_HIGHLIGHT_CHARS || text.split('\n').length > MAX_HIGHLIGHT_LINES;
  if (tooBig) {
    body.classList.remove('has-cm', 'has-md2x');
    body.classList.add('has-src');
    body.innerHTML = srcFallbackHtml(text);
    requestAnimationFrame(() => locateFallbackLine(body, tab._line));
    return;
  }
  body.classList.remove('has-src');
  body.classList.add('has-cm');
  body.innerHTML = '<div class="fp-empty">正在高亮源码…</div>';
  showCodeView(body, text, tab.path, () => seq === viewRenderSeq).then((ed) => {
    if (seq !== viewRenderSeq) return;
    if (ed) { highlightEditorLine(ed, tab._line); return; }
    body.classList.remove('has-cm', 'has-md2x');
    body.classList.add('has-src');
    body.innerHTML = srcFallbackHtml(text);
    requestAnimationFrame(() => locateFallbackLine(body, tab._line));
  });
}

/* ------------------------------------------------------ md2x 嵌入预览 */
/* md2x --embed：预检成功才换 sandbox iframe；任何失败静默停在 renderMarkdown。 */
const MD2X_TIMEOUT_MS = 8000;

function currentTheme() {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark';
}

function workspaceRoots() {
  return [state.boot?.cwd, ...(state.workspaces || []).map((w) => w.path)].filter(Boolean);
}

function postMd2xTheme(frame, theme) {
  try { frame.contentWindow?.postMessage({ type: 'md2x:theme', theme }, '*'); } catch { /* ignore */ }
}

function findMd2xFrame(win) {
  return $$('iframe.fp-md2x-frame').find((f) => f.contentWindow === win) || null;
}

async function upgradeToMd2x(tab, body, seq) {
  const url = withBase(md2xPreviewURL({ cwd: state.cwd, path: tab.path, theme: currentTheme(), nonce: Date.now() }));
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), MD2X_TIMEOUT_MS);
  let res;
  try {
    res = await fetch(url, { credentials: 'same-origin', signal: ctrl.signal });
  } catch {
    return; // 超时 / 网络错误：停在回退视图
  } finally {
    clearTimeout(timer);
  }
  const type = res.headers.get('content-type') || '';
  try { res.body?.cancel?.(); } catch { /* preflight 不读 body，iframe 再取一次（服务端已缓存） */ }
  if (!res.ok || !type.includes('text/html')) return;
  if (seq !== viewRenderSeq || activeConvoTab() !== tab || tab.raw) return;
  const frame = document.createElement('iframe');
  frame.className = 'fp-md2x-frame';
  frame.setAttribute('sandbox', md2xSandbox());
  frame.setAttribute('referrerpolicy', 'no-referrer');
  frame.title = tab.title || fileBaseName(tab.path);
  frame.dataset.md2xPath = tab.path;
  frame.src = url;
  body.classList.remove('has-cm', 'has-src');
  body.classList.add('has-md2x');
  body.innerHTML = '';
  body.appendChild(frame);
}

function initMd2xBridge() {
  window.addEventListener('message', (e) => {
    const frame = findMd2xFrame(e.source);
    const msg = e.data;
    if (!frame || !msg || typeof msg !== 'object') return;
    // sandbox 后 event.origin 是 "null"，只能靠 event.source 校验。
    if (msg.type === 'md2x:ready') {
      frame.dataset.bridge = String(msg.bridge_version || 0);
      postMd2xTheme(frame, currentTheme());
      return;
    }
    if (msg.type === 'md2x:height') {
      const h = Math.max(0, Math.min(200000, Number(msg.height) || 0));
      frame.style.height = h + 'px';
      return;
    }
    if (msg.type === 'md2x:link') {
      const target = md2xLinkTarget(msg.href, frame.dataset.md2xPath || '', workspaceRoots());
      if (!target || !cwdAllowed(target.absPath)) {
        toast('该链接不在工作区，已忽略');
        return;
      }
      openFileViewTab(target.absPath);
    }
  });
}

/* 超大文件（或编辑器资源加载失败）的纯文本兜底：仍然带行号。 */
function srcFallbackHtml(text) {
  const count = text.split('\n').length;
  const nums = Array.from({ length: count }, (_, i) => i + 1).join('\n');
  return `<div class="fp-src"><div class="fp-src-nums" aria-hidden="true">${nums}</div>`
    + `<pre class="fp-file-src">${esc(text)}</pre></div>`;
}

async function loadFileViewTab(tab, { force = false } = {}) {
  if (!tab) return;
  const title = $('#fp-view-title');
  if (title) { title.textContent = tab.title; title.title = tab.path; }
  const sub = $('#fp-view-sub');
  if (sub) sub.textContent = shortPath(tab.path);
  const body = $('#fp-view-body');
  if (!body) return;
  if (isImageFile(tab.path)) { renderFileViewBody(tab, ''); return; }
  if (!force && tab._text != null) { renderFileViewBody(tab, tab._text); return; }
  const seq = ++viewSeq;
  body.classList.remove('has-cm', 'has-src', 'has-md2x');
  body.innerHTML = '<div class="fp-empty">正在读取文件…</div>';
  let j;
  try {
    j = await api('/api/file?cwd=' + encodeURIComponent(state.cwd) + '&path=' + encodeURIComponent(tab.path));
  } catch (err) {
    if (seq === viewSeq && activeConvoTab() === tab) {
      body.classList.remove('has-cm', 'has-src', 'has-md2x');
      body.innerHTML = fileViewErrorHtml(err.message || '读取文件失败', tab.path);
      markUnpreviewable(tab.path);
    }
    return;
  }
  if (seq !== viewSeq || activeConvoTab() !== tab) return;
  if (!j || !j.ok) {
    body.classList.remove('has-cm', 'has-src', 'has-md2x');
    body.innerHTML = fileViewErrorHtml(j?.error?.message || '读取文件失败', tab.path);
    markUnpreviewable(tab.path);
    return;
  }
  tab._text = j.text || '';
  tab._loadedAt = Date.now();
  body.scrollTop = 0;
  renderFileViewBody(tab, tab._text);
}

/* 后台重读当前文件：内容没变不动 DOM；变了按原来的滚动位置重渲染。
 * 窗口重新获得焦点、或缓存超过 10 秒再切回来时调用。 */
async function revalidateFileViewTab(tab) {
  if (!tab || tab.kind !== 'view' || isImageFile(tab.path)) return;
  const seq = ++viewSeq;
  let j;
  try {
    j = await api('/api/file?cwd=' + encodeURIComponent(state.cwd) + '&path=' + encodeURIComponent(tab.path));
  } catch {
    return;
  }
  if (seq !== viewSeq || activeConvoTab() !== tab) return;
  if (!j || !j.ok) return;
  const text = j.text || '';
  tab._loadedAt = Date.now();
  if (text === tab._text) return;
  tab._text = text;
  const body = $('#fp-view-body');
  if (!body) return;
  const top = body.scrollTop;
  renderFileViewBody(tab, text);
  requestAnimationFrame(() => { if (activeConvoTab() === tab) body.scrollTop = top; });
}

function openDiffTab(relPath, side = 'worktree') {
  const file = (gitChanges.data?.files || []).find((f) => f.path === relPath);
  if (!file) { toast('这项改动已不在变更列表里，刷新后再试'); return; }
  const id = 'diff:' + file.path;
  let tab = convoTabById(id);
  if (!tab) {
    const sides = diffSides(file);
    tab = {
      id,
      kind: 'diff',
      title: file.path.slice(file.path.lastIndexOf('/') + 1) || file.path,
      path: file.path,
      side: side === 'staged' && sides.staged ? 'staged' : (sides.worktree ? 'worktree' : 'staged'),
    };
    convoTabs.list.push(tab);
  } else if (side === 'staged' && diffSides(file).staged) {
    tab.side = 'staged';
  }
  activateConvoTab(tab.id);
}

async function loadDiffTab(tab) {
  const file = (gitChanges.data?.files || []).find((f) => f.path === tab.path) || null;
  diffView.tabId = tab.id;
  diffView.file = file;
  diffView.side = tab.side || 'worktree';
  const title = $('#fp-diff-title');
  if (title) {
    title.textContent = tab.path;
    title.title = `${state.cwd}/${tab.path}`;
  }
  renderDiffHead(file);
  const sides = diffSides(file);
  const sidesBox = $('#fp-diff-sides');
  if (sidesBox) {
    sidesBox.hidden = !(file && sides.staged && sides.worktree);
    setDiffSideUI();
  }
  const body = $('#fp-diff-body');
  if (!file) {
    if (body) body.innerHTML = '<div class="fp-empty">这项改动已不在工作区变更里，刷新变更后重试</div>';
    return;
  }
  await loadDiff(file, tab);
}

async function loadDiff(file, tab) {
  const seq = ++diffView.seq;
  const body = $('#fp-diff-body');
  if (!body) return;
  body.innerHTML = '<div class="fp-empty">正在读取改动…</div>';
  const q = new URLSearchParams({
    cwd: state.cwd, path: file.path,
    staged: diffView.side === 'staged' ? '1' : '0',
    untracked: file.untracked ? '1' : '0',
  });
  if (file.oldPath) q.set('old', file.oldPath);
  let j;
  try {
    j = await api('/api/git/diff?' + q.toString());
  } catch (err) {
    if (seq === diffView.seq) body.innerHTML = `<div class="fp-empty">${esc(err.message || '读取改动失败')}</div>`;
    return;
  }
  if (seq !== diffView.seq || activeConvoTab() !== tab) return;
  if (!j.ok) {
    body.innerHTML = `<div class="fp-empty">${esc(j.error?.message || '读取改动失败')}</div>`;
    return;
  }
  if (j.binary) {
    body.innerHTML = '<div class="fp-empty">二进制文件，无法显示文本差异</div>';
    return;
  }
  if (!String(j.diff || '').trim()) {
    body.innerHTML = `<div class="fp-empty">${diffView.side === 'staged' ? '暂存区里没有这项改动' : '没有可显示的改动'}</div>`;
    return;
  }
  body.innerHTML = renderDiff(j.diff)
    + (j.truncated ? '<div class="diff-note">改动过大，只显示前一部分</div>' : '');
  body.scrollTop = 0;
}

/* ------------------------------------------------------------------ picker */

const picker = { path: '', parent: '', dirs: [], index: -1, returnFocus: null };

function quickPaths() {
  const home = state.boot?.home || '';
  return [
    ['主目录', home],
    ['桌面', home + '/Desktop'],
    ['文档', home + '/Documents'],
    ['下载', home + '/Downloads'],
    ['根目录', '/'],
  ].filter(([, p]) => p);
}

function isMobile() {
  return window.matchMedia('(max-width: 820px)').matches || isPhoneLandscape();
}

async function openPicker(start) {
  picker.returnFocus = document.activeElement;
  $('#picker').hidden = false;
  $('#backdrop').hidden = true;
  $('#picker-quick').innerHTML = quickPaths()
    .map(([label, p]) => `<button type="button" data-path="${esc(p)}">${esc(label)}</button>`)
    .join('');
  await loadDir(start || state.cwd || state.boot?.home || '/');
  $('#picker-input').focus();
  $('#picker-input').select();
}

function closePicker() {
  $('#picker').hidden = true;
  picker.returnFocus?.focus?.();
  picker.returnFocus = null;
}

async function loadDir(p) {
  const j = await api('/api/fs?path=' + encodeURIComponent(p || ''));
  if (!j.ok) {
    toast(j.error?.message || '打不开这个目录');
    return false;
  }
  picker.path = j.path;
  picker.parent = j.parent;
  picker.dirs = j.dirs || [];
  picker.index = -1;
  renderPicker();
  return true;
}

function renderPicker() {
  $('#picker-input').value = picker.path;
  $('#picker-here').textContent = picker.path.length > 64 ? '…' + picker.path.slice(-63) : picker.path;
  $('#picker-here').title = picker.path;
  const rows = [];
  if (picker.parent && picker.parent !== picker.path) {
    rows.push(`<div class="dir up" data-path="${esc(picker.parent)}" role="option"><span class="ico">↩</span><span class="nm">.. 上一级</span></div>`);
  }
  picker.dirs.forEach((d, i) => {
    rows.push(`<div class="dir${d.hidden ? ' hidden-dir' : ''}${i === picker.index ? ' sel' : ''}" data-path="${esc(d.path)}" data-i="${i}" role="option"><span class="ico">▸</span><span class="nm">${esc(d.name)}</span></div>`);
  });
  if (!picker.dirs.length) rows.push('<div class="picker-empty">这个目录下没有子目录</div>');
  $('#picker-list').innerHTML = rows.join('');
  $('#picker-list').scrollTop = 0;
}

function pickerMove(delta) {
  if (!picker.dirs.length) return;
  picker.index = (picker.index + delta + picker.dirs.length) % picker.dirs.length;
  renderPicker();
  const el = $(`#picker-list .dir[data-i="${picker.index}"]`);
  el?.scrollIntoView({ block: 'nearest' });
}

/* ------------------------------------------------------------------ menu */

let menuThreadId = null;

const THREAD_MENU = [
  ['rename', '重命名'],
  ['fork', '分叉会话'],
  ['compact', '压缩上下文'],
  ['export', '导出 Markdown'],
  ['export-json', '导出 JSON'],
  ['copy-resume', '复制 resume 命令'],
  ['archive', '归档'],
  ['delete', '删除…', 'danger'],
];

function openThreadMenu(id, anchor) {
  menuThreadId = id;
  const el = $('#thread-menu');
  el.innerHTML = THREAD_MENU.map(([act, label, cls]) =>
    `<button type="button" role="menuitem" data-menu="${act}"${cls ? ` class="${cls}"` : ''}>${label}</button>`).join('');
  el.hidden = false;
  const r = anchor.getBoundingClientRect();
  const width = 170;
  el.style.left = `${Math.min(window.innerWidth - width - 8, Math.max(8, r.right - width))}px`;
  el.style.top = `${Math.min(window.innerHeight - 260, r.bottom + 4)}px`;
  anchor.setAttribute('aria-expanded', 'true');
  el.dataset.anchor = '';
  const close = (e) => {
    if (e && e.type === 'pointerdown' && (el.contains(e.target) || anchor.contains(e.target))) return;
    el.hidden = true;
    anchor.setAttribute('aria-expanded', 'false');
    document.removeEventListener('pointerdown', close, true);
    window.removeEventListener('blur', close);
    menuThreadId = null;
  };
  setTimeout(() => {
    document.addEventListener('pointerdown', close, true);
    window.addEventListener('blur', close);
  }, 0);
}

let dialogResolve = null;
let dialogPrevFocus = null;
let dialogMode = 'confirm';

function openDialog({ title, text = '', prompt = null, placeholder = '', okText = '确定', cancelText = '取消', danger = false }) {
  const modal = $('#dialog');
  if (!modal) return Promise.resolve(null);
  if (!modal.hidden) closeDialog(null);
  dialogMode = prompt === null ? 'confirm' : 'prompt';
  dialogPrevFocus = document.activeElement;
  $('#dialog-title').textContent = title || '';
  const desc = $('#dialog-text');
  desc.textContent = text;
  desc.hidden = !text;
  const field = $('#dialog-input');
  field.hidden = prompt === null;
  if (prompt !== null) {
    field.value = prompt;
    field.placeholder = placeholder;
  }
  const ok = $('#dialog-ok');
  ok.textContent = okText;
  ok.className = 'btn ' + (danger ? 'danger' : 'primary');
  ok.disabled = false;
  $('#dialog-cancel').textContent = cancelText;
  modal.hidden = false;
  const sync = () => { if (dialogMode === 'prompt') ok.disabled = !field.value.trim(); };
  field.oninput = sync;
  sync();
  setTimeout(() => {
    if (dialogMode === 'prompt') { field.focus(); field.select(); }
    else ok.focus();
  }, 30);
  return new Promise((resolve) => { dialogResolve = resolve; });
}

function closeDialog(value = null) {
  const modal = $('#dialog');
  if (!modal || modal.hidden) return;
  modal.hidden = true;
  const resolve = dialogResolve;
  dialogResolve = null;
  if (dialogPrevFocus && document.contains(dialogPrevFocus)) {
    try { dialogPrevFocus.focus(); } catch {}
  }
  dialogPrevFocus = null;
  if (resolve) resolve(value);
}

function appConfirm(opts) {
  return openDialog({ ...opts, prompt: null }).then((value) => value === true);
}

function appPrompt(opts) {
  return openDialog({ ...opts, prompt: opts.value ?? '' }).then((value) => (typeof value === 'string' ? value : null));
}

/* -------------------------------------------- 优化面板 */

const costPanel = { data: null, loading: false, error: '' };

function costStatusText(status) {
  return ({ ok: '已符合', unset: '未设置', different: '与建议不同', info: '只读' })[status] || status || '只读';
}

function updateCostApplyButton() {
  const btn = $('#cost-apply');
  if (!btn) return;
  const keys = $$('#cost-body input[data-cost-key]:checked');
  btn.disabled = keys.length === 0;
  btn.textContent = keys.length ? `应用选中项（${keys.length}）` : '应用选中项';
}

function renderCostPanel() {
  const body = $('#cost-body');
  const sub = $('#cost-sub');
  const applyBtn = $('#cost-apply');
  if (!body || !applyBtn) return;
  const d = costPanel.data;
  if (sub) {
    const bits = [d?.provider || state.boot?.provider, d?.model || state.boot?.defaultModel, d?.configPath ? prettyPath(d.configPath) : ''];
    sub.textContent = bits.filter(Boolean).join(' · ') || '读取当前会话与 Codex 配置';
  }
  if (costPanel.loading) {
    body.innerHTML = '<div class="cost-note">正在读取 Codex 配置…</div>';
    applyBtn.hidden = true;
    return;
  }
  if (costPanel.error) {
    body.innerHTML = `<div class="cost-error">${esc(costPanel.error)}</div>`;
    applyBtn.hidden = true;
    return;
  }
  const items = d?.items || [];
  const rows = items.map((it) => {
    const checked = it.apply && it.editable ? ' checked' : '';
    const disabled = it.editable ? '' : ' disabled';
    const status = it.status || 'info';
    const recommended = it.editable ? `<span class="cost-rec">→ ${esc(fmtConfigValue(it.recommended, it.unit))}</span>` : '';
    return `<label class="cost-row">
      <input type="checkbox" data-cost-key="${esc(it.key)}"${checked}${disabled} />
      <span class="cost-row-main">
        <span class="cost-row-title"><span>${esc(it.label)}</span><code class="cost-key">${esc(it.key)}</code><span class="cost-badge ${esc(status)}">${esc(costStatusText(status))}</span></span>
        <span class="cost-why">${esc(it.why)}</span>
      </span>
      <span class="cost-val">${esc(fmtConfigValue(it.current, it.unit))} ${recommended}</span>
    </label>`;
  }).join('');
  const p = d?.pricing || costPricingData();
  const priceNote = p
    ? `价格：${p.source === 'override' ? '本地覆盖' : '内置'} · ${esc(p.currency)}/百万 tokens · 忙时 ${p.peakStart}:00–${p.peakEnd}:00 · ${esc(p.timezone)}${p.note ? ` · ${esc(p.note)}` : ''}`
    : '未找到价格表';
  body.innerHTML = `
    <section class="cost-sec"><h3>配置体检</h3>${rows || '<div class="cost-note">没有可检查的配置项。</div>'}</section>
    <section class="cost-sec"><h3>价格与写入</h3>
      <div class="cost-note">${priceNote}<br />
      覆盖文件：<code>${esc(prettyPath(p?.file || ''))}</code><br />
      写入目标：<code>${esc(prettyPath(d?.configPath || ''))}</code>，写前备份到 <code>${esc(prettyPath(d?.backupsDir || ''))}</code>。<br />
      <strong>为避免当前会话缓存失效，应用后不热加载，新会话生效。</strong></div>
    </section>`;
  applyBtn.hidden = false;
  updateCostApplyButton();
}

async function loadCostPanel() {
  costPanel.loading = true;
  costPanel.error = '';
  renderCostPanel();
  const j = await api('/api/cost');
  costPanel.loading = false;
  if (!j.ok) {
    costPanel.error = j.error?.message || '读取 Codex 配置失败';
    renderCostPanel();
    return;
  }
  costPanel.data = j;
  if (j.pricing) state.costPricing = j.pricing;
  renderCostPanel();
}

/* -------------------------------------------- 设置 */

// .gitignore 过滤是服务端开关：值存在 cdx 状态目录里，整个工作区只有一份，
// 所有标签页/浏览器共用，所以不能放 localStorage。默认开启。
function gitIgnoreFilterOn() {
  return state.settings?.gitIgnoreFilter !== false;
}

// 「变更」标签是实例级开关：默认关闭，所有标签页/浏览器共用一个值。
function changesTabEnabled() {
  return state.settings?.changesTab === true;
}

function keepTitleOnShortCommandEnabled() {
  return state.settings?.keepTitleOnShortCommand !== false;
}

async function loadSettings() {
  try {
    const j = await api('/api/settings');
    if (j.ok && j.settings) state.settings = j.settings;
  } catch (err) {
    // 读取失败就按默认值显示：过滤仍然默认开启。
  }
  return state.settings;
}

async function saveSetting(patch) {
  const j = await api('/api/settings', patch);
  if (!j.ok) throw new Error(j.error?.message || '保存设置失败');
  state.settings = j.settings || { ...(state.settings || {}), ...patch };
  return state.settings;
}

async function saveGitIgnoreFilter(on) {
  const st = await saveSetting({ gitIgnoreFilter: !!on });
  // 过滤在服务端做，缓存里还是旧列表，必须丢掉重拉。
  await refreshFileTree(state.cwd, { force: true });
  return st;
}

async function saveChangesTab(on) {
  const st = await saveSetting({ changesTab: !!on });
  applyChangesTabSetting();
  return st;
}

async function saveKeepTitleOnShortCommand(on) {
  return saveSetting({ keepTitleOnShortCommand: !!on });
}

async function savePinnedMax(n) {
  const j = await api('/api/settings', { pinnedMax: n });
  if (!j.ok) throw new Error(j.error?.message || '保存设置失败');
  state.settings = j.settings || { ...(state.settings || {}), pinnedMax: n };
  if (Array.isArray(j.workspaces)) state.workspaces = j.workspaces;
  if (Array.isArray(j.hidden)) state.hidden = j.hidden;
  schedulePaintWorkspaces();
  if (j.unpinned > 0) toast(`已取消 ${j.unpinned} 个较早的置顶`);
  return state.settings;
}

async function saveAttentionReadLimit(n) {
  const j = await api('/api/settings', { attentionReadLimit: n });
  if (!j.ok) throw new Error(j.error?.message || '保存设置失败');
  state.settings = j.settings || { ...(state.settings || {}), attentionReadLimit: n };
  state.readQueue = trimReadQueue(state.readQueue, attentionReadLimitOf(state.settings));
  schedulePaintWorkspaces();
  return state.settings;
}

async function saveDefaultPermission(value) {
  const st = await saveSetting({ defaultPermission: value });
  const saved = defaultPermissionOf(st);
  // 新会话界面（尚未创建 thread、未在运行）立即跟着变；已有会话不动。
  if (!state.threadId && !state.running) {
    state.ddPerm?.setValue(saved);
    appliedPermission = saved;
  }
  return st;
}

// 设置里的两个下拉复用输入区的 createDropdown，不再依赖原生 <select>。
// 选项直接放在触发器右侧，菜单向上展开，和设置面板的圆角/描边保持一致。
function buildSettingsSelects() {
  const perm = $('#settings-default-permission');
  if (perm && !state.ddSettingsPerm) {
    state.ddSettingsPerm = createDropdown(perm, {
      title: '新会话默认权限',
      options: PERMISSION_PRESETS.map((p) => ({
        value: p.value, label: p.label, desc: p.desc, danger: p.danger,
      })),
      value: defaultPermissionOf(state.settings),
      onSelect: (v) => {
        saveDefaultPermission(v).catch((err) => {
          state.ddSettingsPerm?.setValue(defaultPermissionOf(state.settings));
          toast(err.message || '保存设置失败');
        });
      },
    });
  }

  const pinned = $('#settings-pinned-max');
  if (pinned && !state.ddSettingsPinned) {
    state.ddSettingsPinned = createDropdown(pinned, {
      title: '工作区置顶上限',
      options: Array.from({ length: 9 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) })),
      value: String(pinnedMaxOf(state.settings)),
      onSelect: (v) => {
        savePinnedMax(Number(v)).catch((err) => {
          state.ddSettingsPinned?.setValue(String(pinnedMaxOf(state.settings)));
          toast(err.message || '保存设置失败');
        });
      },
    });
  }

  const readLimit = $('#settings-read-limit');
  if (readLimit && !state.ddSettingsReadLimit) {
    state.ddSettingsReadLimit = createDropdown(readLimit, {
      title: '已读条数',
      options: READ_LIMIT_OPTIONS.map((n) => ({ value: String(n), label: String(n) })),
      value: String(attentionReadLimitOf(state.settings)),
      onSelect: (v) => {
        saveAttentionReadLimit(Number(v)).catch((err) => {
          state.ddSettingsReadLimit?.setValue(String(attentionReadLimitOf(state.settings)));
          toast(err.message || '保存设置失败');
        });
      },
    });
  }
}

function syncSettingsUi() {
  const activity = $('#settings-activity');
  if (activity) activity.checked = activityEnabled();
  const gi = $('#settings-gitignore');
  if (gi) gi.checked = gitIgnoreFilterOn();
  const ct = $('#settings-changes');
  if (ct) ct.checked = changesTabEnabled();
  const title = $('#settings-short-title');
  if (title) title.checked = keepTitleOnShortCommandEnabled();
  const notify = $('#settings-notify');
  if (notify) notify.checked = notifyEnabled();
  state.ddSettingsPinned?.setValue(String(pinnedMaxOf(state.settings)));
  state.ddSettingsPerm?.setValue(defaultPermissionOf(state.settings));
  state.ddSettingsReadLimit?.setValue(String(attentionReadLimitOf(state.settings)));
}

function switchSettingsTab(tab) {
  const isCost = tab === 'cost';
  $('#tab-general')?.classList.toggle('active', !isCost);
  $('#tab-cost')?.classList.toggle('active', isCost);
  $('#tab-general')?.setAttribute('aria-selected', String(!isCost));
  $('#tab-cost')?.setAttribute('aria-selected', String(isCost));
  const tabG = $('#tab-general');
  const tabC = $('#tab-cost');
  if (tabG) tabG.tabIndex = isCost ? -1 : 0;
  if (tabC) tabC.tabIndex = isCost ? 0 : -1;
  const paneG = $('#pane-general');
  const paneC = $('#pane-cost');
  if (paneG) paneG.hidden = isCost;
  if (paneC) paneC.hidden = !isCost;
  if (!isCost) return;
  const guard = $('#cost-guard');
  if (guard) guard.checked = costGuardOn();
  if (costPanel.data || costPanel.loading) {
    renderCostPanel();
    return;
  }
  costPanel.error = '';
  loadCostPanel().catch((e) => {
    costPanel.loading = false;
    costPanel.error = e.message || String(e);
    renderCostPanel();
  });
}

function openSettings(tab = 'general') {
  const modal = $('#settings');
  if (!modal) return;
  if (tab === 'cost' && !costPanel.loading) {
    costPanel.data = null;
    costPanel.error = '';
  }
  syncSettingsUi();
  // 服务端开关以服务端为准，打开面板时拉一次，避免多标签页显示过期状态。
  const changesBefore = changesTabEnabled();
  loadSettings().then(() => {
    syncSettingsUi();
    state.readQueue = trimReadQueue(state.readQueue, attentionReadLimitOf(state.settings));
    schedulePaintWorkspaces();
    // 另一个标签页改过开关时才动标签栏，避免把用户手动关掉的「变更」重新塞回来。
    if (changesTabEnabled() !== changesBefore) applyChangesTabSetting();
  }).catch(() => {});
  modal.hidden = false;
  switchSettingsTab(tab);
  // Focus the container, not a button: Safari treats script focus as
  // :focus-visible and would paint a ring that Chrome does not show.
  setTimeout(() => $('#settings-dialog')?.focus(), 30);
}

function closeSettings() {
  const modal = $('#settings');
  if (modal) modal.hidden = true;
}

/* -------------------------------------------- 安装为桌面应用（PWA） */

// Chrome 在页面满足安装条件（manifest + 192/512 图标）时派发
// beforeinstallprompt；存下事件后由设置里的按钮显式触发。
let installPrompt = null;

function standaloneMode() {
  return matchMedia('(display-mode: standalone)').matches ||
    matchMedia('(display-mode: minimal-ui)').matches ||
    matchMedia('(display-mode: window-controls-overlay)').matches;
}

function syncInstallUi() {
  const row = $('#settings-install');
  if (row) row.hidden = !installPrompt || standaloneMode();
}

function initInstall() {
  // 安装图标 / beforeinstallprompt 需要带 fetch 处理的 SW；sw.js 只转发不缓存。
  if ('serviceWorker' in navigator) {
    navigator.serviceWorker.register(withBase('sw.js')).catch(() => { /* 非安全上下文或注册失败时忽略 */ });
  }
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault();
    installPrompt = e;
    syncInstallUi();
  });
  window.addEventListener('appinstalled', () => {
    installPrompt = null;
    syncInstallUi();
    toast('已安装为桌面应用，可从启动台直接打开');
  });
  $('#settings-install-btn')?.addEventListener('click', async () => {
    if (!installPrompt) return;
    const prompt = installPrompt;
    installPrompt = null;
    prompt.prompt();
    try {
      await prompt.userChoice;
    } catch { /* 用户取消 */ }
    syncInstallUi();
  });
  syncInstallUi();
}

/* ---------------------------------------------------- 软键盘与可视视口 */

// iOS Safari 弹出键盘时不会缩小布局视口：输入框还停在屏幕底部，键盘直接
// 盖住输入框下方那行指标（只剩最上面的「x 轮」）；Safari 的自动平移又会把
// 顶栏推出屏幕。跟随 visualViewport 把 #app 收到可视区高度，输入框和整行
// 指标就都留在键盘上方；键盘收起后自动还原。
//
// 双指缩放时 visualViewport.height 也会变小，但那不是键盘；scale 偏离 1
// 时保持现状。60px 阈值用来滤掉地址栏收起/展开和滚动回弹。
function initVisualViewport() {
  // 只有触摸设备会弹软键盘。桌面鼠标 / WKWebView 没有软键盘，且 macOS 窗口
  // 缩放瞬间 visualViewport 与 100dvh 探针会短暂错位，会被误判成键盘弹出后一直挂着。
  if (!window.matchMedia('(pointer: coarse)').matches) return;
  const vv = window.visualViewport;
  if (!vv) return;
  const app = document.getElementById('app');
  // 用一个 0 宽的探针读出当前 100dvh 的实际像素：dvh 与 #app 用的是同一
  // 基准，键盘不改 dvh 时它就是布局视口高度，改了也不会重复扣减。
  const probe = document.createElement('div');
  probe.setAttribute('aria-hidden', 'true');
  probe.style.cssText = 'position:fixed;top:0;left:0;width:0;height:100vh;height:100dvh;visibility:hidden;pointer-events:none';
  document.body.appendChild(probe);
  let applied = -1;
  let raf = 0;
  let settle = 0;
  const apply = () => {
    raf = 0;
    if (Math.abs(vv.scale - 1) > 0.01) return;
    // innerHeight 在部分 iOS 版本里会被换成可视视口高度，不能当基准。
    const layoutH = Math.round(probe.getBoundingClientRect().height) ||
      Math.round(document.documentElement.clientHeight);
    const inset = Math.max(0, Math.round(layoutH - vv.height - vv.offsetTop));
    const kb = inset > 60 ? inset : 0;
    if (kb === applied) return;
    applied = kb;
    // 直接写 #app 内联高度，不走 custom property + calc + dvh：WebKit 在
    // 自定义属性变化后可能不重算 calc 高度；内联 height 总能触发重排。
    if (app) app.style.height = kb > 0 ? `${layoutH - kb}px` : '';
    document.body.classList.toggle('kb-open', kb > 0);
    // 会话区矮了一截，正在跟底阅读时重新贴底，别把最新一条顶出视野。
    if (kb > 0 && state.nearBottom) scrollToBottom(true);
  };
  const schedule = () => { if (!raf) raf = requestAnimationFrame(apply); };
  // 方向 / 窗口变化时先算一次，等布局稳定（250ms）后再复算一次，避免瞬时
  // 错位把软键盘状态挂住。
  const scheduleSettle = () => {
    schedule();
    clearTimeout(settle);
    settle = setTimeout(apply, 250);
  };
  vv.addEventListener('resize', schedule);
  vv.addEventListener('scroll', schedule);
  window.addEventListener('resize', scheduleSettle);
  window.addEventListener('orientationchange', scheduleSettle);
  apply();
}

/* ---------------------------------------------------- 视口单位刷新 */

// macOS 12 的 WKWebView 在窗口缩放后经常把 100vh / 100dvh 卡在上一次布局的
// 像素值上（innerHeight 已是新值，视口单位却不重算，#app 停在旧高度），直到
// 根元素发生一次样式失效才恢复。缩放后的下一个任务里写一下根元素上的自定义
// 属性，强迫 WebKit 重新解析视口单位；必须在下一个任务里做——在 resize 事件
// 里同步改，会被 WebKit 随后的视口更新吞掉。
function initViewportUnitRefresh() {
  if (window.matchMedia('(pointer: coarse)').matches) return;
  const root = document.documentElement;
  let seq = 0;
  let pending = false;
  window.addEventListener('resize', () => {
    if (pending) return;
    pending = true;
    setTimeout(() => {
      pending = false;
      root.style.setProperty('--viewport-refresh', String(++seq));
    }, 0);
  });
}

async function applyCostConfig() {
  const keys = $$('#cost-body input[data-cost-key]:checked').map((el) => el.dataset.costKey);
  if (!keys.length) return;
  const btn = $('#cost-apply');
  btn.disabled = true;
  btn.textContent = '写入中…';
  const j = await api('/api/cost/apply', { keys });
  if (!j.ok) {
    toast(j.error?.message || '写入失败', 6000);
    updateCostApplyButton();
    return;
  }
  const n = j.changed?.length || 0;
  toast(`已写入 ${n} 项${j.backupPath ? '，原配置已备份' : ''}；新会话生效`, 6000);
  await loadCostPanel();
  refreshBootstrap().catch(() => {});
}

async function confirmCompactCost() {
  if (!costGuardOn()) return true;
  const total = Number(state.usage?.total?.totalTokens || 0);
  if (total < 10000) return true;
  return appConfirm({
    title: '压缩会打断缓存',
    text: `压缩会重写历史，下一次请求必然全量 miss 一次。当前会话已累计 ${fmtNum(total)} tokens；如果只是任务切换，新开会话通常更省。`,
    okText: '仍然压缩',
  });
}

function confirmDialog() {
  const modal = $('#dialog');
  if (!modal || modal.hidden) return;
  if (dialogMode === 'prompt') {
    const value = $('#dialog-input').value.trim();
    if (!value) return;
    closeDialog(value);
    return;
  }
  closeDialog(true);
}

async function handleThreadMenu(act) {
  const id = menuThreadId;
  if (!id) return;
  const thread = state.threads.find((t) => t.id === id);
  $('#thread-menu').hidden = true;
  if (act === 'rename') {
    const name = await appPrompt({
      title: '重命名会话',
      text: '换一个更好找的名字，只影响本地会话列表。',
      value: threadLabel(thread || { id }),
      okText: '保存',
    });
    if (name == null) return;
    const trimmed = name.trim();
    if (!trimmed) return;
    const j = await api('/api/threads/rename', { threadId: id, name: trimmed });
    if (!j.ok) return toast(j.error?.message || '重命名失败');
    // 手动命名的会话不再被每轮提问自动覆盖。
    LS.set('renamed:' + id, 1);
    if (thread) thread.name = trimmed;
    if (id === state.threadId) { state.title = trimmed; paintHeader(); }
    schedulePaintWorkspaces();
    return;
  }
  if (act === 'fork') {
    const j = await api('/api/threads/fork', { threadId: id });
    if (!j.ok) return toast(j.error?.message || '分叉失败');
    const newId = j.result?.thread?.id;
    if (!newId) return toast('分叉成功，但没有拿到新会话 ID');
    await loadThreads({ reset: true });
    resumeThread(newId).catch(() => {});
    return;
  }
  if (act === 'compact') {
    if (!(await confirmCompactCost())) return;
    const j = await api('/api/threads/compact', { threadId: id });
    if (!j.ok) return toast(j.error?.message || '压缩失败');
    toast('正在压缩上下文…');
    return;
  }
  if (act === 'export') {
    exportThread(id).catch((e) => toast(e.message));
    return;
  }
  if (act === 'export-json') {
    const thread = id === state.threadId
      ? { id, name: state.title, cwd: state.cwd, items: await fullSessionItems(id) }
      : { id, items: [] };
    const blob = new Blob([JSON.stringify({ ...thread, exportedAt: new Date().toISOString() }, null, 2)], { type: 'application/json;charset=utf-8' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `${(state.title || 'codex').replace(/[\\/:*?"<>|]+/g, '_').slice(0, 60) || 'codex'}.json`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    toast('已导出 JSON');
    return;
  }
  if (act === 'copy-resume') {
    copyText(`codex resume ${id}`).then(() => toast('已复制：codex resume ' + id));
    return;
  }
  if (act === 'archive') {
    const j = await api('/api/threads/archive', { threadId: id, archived: true });
    if (!j.ok) return toast(j.error?.message || '归档失败');
    state.threads = state.threads.filter((t) => t.id !== id);
    if (id === state.threadId) newThread();
    schedulePaintWorkspaces();
    toast('已归档');
    return;
  }
  if (act === 'delete') {
    const label = threadLabel(thread || { id });
    const ok = await appConfirm({
      title: '删除这个会话？',
      text: `「${label}」会从本地永久删除，记录和上下文都无法恢复。`,
      okText: '删除',
      danger: true,
    });
    if (!ok) return;
    const j = await api('/api/threads/delete', { threadId: id });
    if (!j.ok) return toast(j.error?.message || '删除失败');
    state.threads = state.threads.filter((t) => t.id !== id);
    if (id === state.threadId) newThread();
    schedulePaintWorkspaces();
    toast('已删除');
  }
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch { /* fall through to the legacy copy command */ }
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.cssText = 'position:fixed;left:-9999px;top:0;opacity:0';
  document.body.appendChild(ta);
  ta.select();
  let ok = false;
  try { ok = document.execCommand('copy'); } catch { /* ignore */ }
  ta.remove();
  return ok;
}

function composerSelection(input) {
  const value = input.value;
  const start = Math.max(0, Math.min(value.length, input.selectionStart ?? value.length));
  const end = Math.max(start, Math.min(value.length, input.selectionEnd ?? start));
  return { value, start, end };
}

function restoreComposerSelection(input, snapshot) {
  input.focus();
  input.setSelectionRange(snapshot.start, snapshot.end);
}

function composerSnapshotChanged(input, snapshot) {
  if (input.value === snapshot.value) return false;
  toast('输入内容已变化，请重新打开编辑菜单', 3600);
  return true;
}

function applyComposerRange(input, next, inputType, data) {
  input.value = next.value;
  input.focus();
  input.setSelectionRange(next.caret, next.caret);
  input.dispatchEvent(new InputEvent('input', { bubbles: true, inputType, data }));
  autosize();
}

/** ClipboardItem 中的受支持图片逐个转成待上传的 File，单张失败不阻断其余。 */
async function clipboardPasteFiles(plan) {
  const files = [];
  const total = plan.images.length;
  for (let i = 0; i < total; i += 1) {
    const { item, type } = plan.images[i];
    try {
      const blob = await item.getType(type);
      if (blob) files.push(new File([blob], clipboardImageName(type, i, total), { type }));
    } catch { /* 单张读取失败时继续处理其他图片 */ }
  }
  return files;
}

/** 从 ClipboardItem 取 text/plain 正文，缺失或读取失败返回空串。 */
async function clipboardItemText(items) {
  const source = (items || []).find(
    (item) => [...(item?.types || [])].some((type) => String(type).toLowerCase() === 'text/plain'),
  );
  if (!source) return '';
  try {
    const blob = await source.getType('text/plain');
    return blob ? await blob.text() : '';
  } catch {
    return '';
  }
}

async function composerEditAction(input, snapshot, action) {
  if (input.disabled || composerSnapshotChanged(input, snapshot)) return;
  restoreComposerSelection(input, snapshot);

  if (action === 'copy' || action === 'cut') {
    const selected = input.value.slice(snapshot.start, snapshot.end);
    if (!selected) return;
    const copied = await copyText(selected);
    if (!copied) {
      toast('复制失败，请允许剪贴板访问后重试', 4200);
      return;
    }
    if (composerSnapshotChanged(input, snapshot)) return;
    restoreComposerSelection(input, snapshot);
    if (action === 'copy') return;

    let deleted = false;
    try { deleted = document.execCommand('delete'); } catch { /* use range fallback */ }
    if (!deleted) {
      applyComposerRange(input, deleteTextRange(input.value, snapshot.start, snapshot.end), 'deleteContentBackward', null);
    }
    return;
  }

  if (action !== 'paste') {
    toast('当前浏览器无法读取剪贴板，请使用 ⌘V / Ctrl+V', 4200);
    return;
  }
  const canReadItems = typeof navigator.clipboard?.read === 'function';
  const canReadText = typeof navigator.clipboard?.readText === 'function';
  if (!canReadItems && !canReadText) {
    toast('当前浏览器无法读取剪贴板，请使用 ⌘V / Ctrl+V', 4200);
    return;
  }
  let files = [];
  let inserted = '';
  if (canReadItems) {
    let items;
    try {
      items = await navigator.clipboard.read();
    } catch {
      toast('无法读取剪贴板，请允许访问后重试或使用 ⌘V / Ctrl+V', 4600);
      return;
    }
    const plan = clipboardPastePlan(items);
    if (!plan.images.length && !plan.text) {
      toast(plan.unsupported
        ? '剪贴板里的图片格式不支持（仅支持 PNG/JPEG/GIF/WebP）'
        : '剪贴板里没有可粘贴的内容');
      return;
    }
    files = await clipboardPasteFiles(plan);
    if (plan.text) inserted = await clipboardItemText(items);
    if (!files.length && !inserted) {
      // 有计划却一张都没读出来，通常是权限或浏览器拒绝，而非剪贴板为空。
      if (plan.images.length) {
        toast('无法读取剪贴板，请允许访问后重试或使用 ⌘V / Ctrl+V', 4600);
      } else {
        toast('剪贴板里没有可粘贴的内容');
      }
      return;
    }
    restoreComposerSelection(input, snapshot);
  } else {
    try {
      inserted = await navigator.clipboard.readText();
    } catch {
      toast('无法读取剪贴板，请允许访问后重试或使用 ⌘V / Ctrl+V', 4600);
      return;
    }
    if (!inserted) {
      toast('剪贴板里没有可粘贴的内容');
      return;
    }
  }
  if (files.length) await addFiles(files);
  if (!inserted) return;
  if (composerSnapshotChanged(input, snapshot)) return;
  restoreComposerSelection(input, snapshot);
  let done = false;
  try { done = document.execCommand('insertText', false, inserted); } catch { /* use range fallback */ }
  if (!done) {
    applyComposerRange(
      input,
      replaceTextRange(input.value, snapshot.start, snapshot.end, inserted),
      'insertText',
      inserted,
    );
  }
}

function composerMenuItems(input, snapshot = composerSelection(input)) {
  const available = editMenuState({
    selectionStart: snapshot.start,
    selectionEnd: snapshot.end,
    readOnly: input.readOnly,
    disabled: input.disabled,
    canPaste: typeof navigator.clipboard?.read === 'function' || typeof navigator.clipboard?.readText === 'function',
  });
  return [
    { label: '剪切', disabled: !available.cut, action: () => composerEditAction(input, snapshot, 'cut') },
    { label: '复制', disabled: !available.copy, action: () => composerEditAction(input, snapshot, 'copy') },
    { label: '粘贴', disabled: !available.paste, action: () => composerEditAction(input, snapshot, 'paste') },
  ];
}

function openComposerMenu(x, y, input = $('#input')) {
  if (!input || input.disabled) return;
  const snapshot = composerSelection(input);
  openCtxMenu(x, y, composerMenuItems(input, snapshot));
}

/* ------------------------------------------------- 产物链接（回复正文 → 右栏） */

/** 该 turn 的新增产物候选集，按 artifactVersion 缓存；items 取自 state.order。 */
function artifactsForTurn(turnId) {
  const key = turnId || '';
  const cached = artifactCache.get(key);
  if (cached && cached.version === artifactVersion) return cached.value;
  const items = state.order.map((id) => state.items.get(id)).filter(Boolean);
  const list = collectArtifacts(items, key, state.cwd);
  // 持久化的 git 差分产物与 fileChange 产物同源合并（规格 §2.5）：按绝对路径去重。
  const fromGit = [];
  for (const abs of artDock.byTurn.get(key) || []) {
    const norm = normalizeArtifactPath(abs, state.cwd);
    if (norm) fromGit.push({ ...norm, kind: 'add', src: 'git' });
  }
  const merged = mergeArtifacts(mergeArtifacts(list, fromGit), liveArtifacts.list(key));
  const value = { list: merged, candidates: artifactCandidates(merged) };
  artifactCache.set(key, { version: artifactVersion, value });
  return value;
}

/** 文件更新到达后，把该 turn 已完成的最终回复重新渲染并重挂产物链（合并多次更新）。 */
function scheduleRelinkTurnArtifacts(turnId) {
  const key = turnId || '';
  if (relinkTimers.has(key)) return;
  const t = setTimeout(() => {
    relinkTimers.delete(key);
    relinkTurnArtifacts(key || null);
  }, 0);
  relinkTimers.set(key, t);
}

function relinkTurnArtifacts(turnId) {
  fileRefCache.clear();
  const want = turnId || state.turnId;
  for (const id of state.order) {
    const it = state.items.get(id);
    if (!it || it.type !== 'agentMessage') continue;
    if (it._streaming || isCommentary(it.phase)) continue;
    const turn = it._turnId || state.turnId;
    if (want && turn && turn !== want) continue;
    const text = it.text || '';
    const node = $(`#messages .item[data-id="${cssEsc(it.id)}"]`);
    if (!node) continue;
    if (hasThinkMarkup(text)) {
      // think 感知重渲染：整段重建后由 paintAgentThink 只对 answer-md 挂链，不压平思考块。
      delete node.dataset.thinkShape;
      paintAgentThink(it, node, text);
      continue;
    }
    const body = node.querySelector('.msg-body');
    if (!body) continue;
    body.innerHTML = markdownHtml(it.id, text, it.phase);
    scheduleFileLinkify(body, turn);
    highlightRenderedCode(body);
    body._text = text;
    body._streamNode = null;
  }
}

/* ------------------------------------------------- 产物坞（本轮产物 → 右栏）
 * 规格：docs/superpowers/specs/2026-12-09-artifact-git-sources-and-strip.md
 * 候选来源 = fileChange ∪ git 差分 ∪ imageGeneration；git 差分在回合前后各取一次
 * 工作区状态快照，结果按会话持久化，刷新后仍能看到。 */

const artDock = {
  threadId: '',        // 当前装载的会话，异步收尾时据此判断是否已被切走
  turns: [],           // 持久化回合 { turnId, at, paths }，新在前
  byTurn: new Map(),   // turnId -> Set(abs)
  job: null,           // { turnId, cwd, p }：回合开始时拍的 git 快照
};

function artStorageKey(id) { return 'art:' + id; }

/* 内容区视图：'chat' | 'artifacts' | 'file'（文件预览 / 改动预览）；子智能体回放用
 * agentViewer.open 表示，与三者互斥。file 模式下看哪个标签记在 convoView.fileId。 */
const convoView = { mode: 'chat', fileId: '' };

/* 会话区 tab 栏里的文件标签（view:<绝对路径> / diff:<相对路径>），与「会话」「产物」
 * 同一个 tab 栏，可关闭。文件属于工作区不属于会话：切会话不清空。 */
const convoTabs = { list: [] };

function convoTabById(id) {
  return convoTabs.list.find((t) => t.id === id) || null;
}

function activeConvoTab() {
  return convoView.mode === 'file' ? convoTabById(convoView.fileId) : null;
}

/* #file-view 里的两个 pane：文件预览与改动预览，按当前标签的 kind 二选一。 */
function showFilePane(kind) {
  const diff = $('#fp-pane-diff');
  const view = $('#fp-pane-view');
  if (diff) diff.hidden = kind !== 'diff';
  if (view) view.hidden = kind !== 'view';
}

function applyConvoView() {
  const art = convoView.mode === 'artifacts';
  const file = convoView.mode === 'file';
  const view = $('#artifact-view');
  if (view) view.hidden = !art;
  const fileView = $('#file-view');
  if (fileView) fileView.hidden = !file;
  if (file) showFilePane(activeConvoTab()?.kind);
  const messages = $('#messages');
  if (messages) messages.hidden = art || file || agentViewer.open;
  if (art) paintArtifactView();
  invalidateRailPositions();
  hideRailPreview();
  scheduleRailRender();
}

function setConvoView(mode) {
  if (mode === 'artifacts' && !artifactTotal()) mode = 'chat';
  if (mode === 'file' && !convoTabById(convoView.fileId)) mode = 'chat';
  if ((mode === 'artifacts' || mode === 'file') && agentViewer.open) closeAgentView();
  convoView.mode = mode;
  applyConvoView();
  paintAgentTabs();
}

function rebuildArtifactIndex() {
  artDock.byTurn = new Map();
  for (const t of artDock.turns) artDock.byTurn.set(t.turnId, new Set(t.paths || []));
}

/** 切会话时装载该会话的产物回合；新会话传空串即清空。 */
function loadArtifactTurns(id, { paint = true } = {}) {
  artDock.threadId = id || '';
  artDock.turns = parseArtifactTurns(id ? LS.get(artStorageKey(id), []) : []);
  artDock.job = null;
  artDock.expand = false;
  rebuildArtifactIndex();
  artifactVersion++;
  if (paint) refreshArtifacts();
}

async function readGitSnapshot(cwd) {
  if (!cwd) return null;
  let timer = null;
  try {
    const payload = await Promise.race([
      api('/api/git/status?cwd=' + encodeURIComponent(cwd)),
      new Promise((resolve) => { timer = setTimeout(() => resolve(null), 3000); }),
    ]);
    return snapshotGitFiles(payload);
  } catch {
    return null;
  } finally {
    if (timer) clearTimeout(timer);
  }
}

/** 提交前拍好的 S0 随 turn/started 交给当前回合；不能可靠取得时只退回 fileChange。 */
function startArtifactTurn(turnId, baseline = null) {
  const cwd = state.cwd;
  if (!turnId || !cwd) { artDock.job = null; return; }
  const token = liveArtifacts.start({ threadId: state.threadId, turnId, cwd, baseline });
  artDock.job = { turnId, cwd, baseline, token };
}

function paintLiveArtifacts(turnId) {
  artifactVersion++;
  artifactCache.delete(turnId);
  scheduleRelinkTurnArtifacts(turnId);
  refreshArtifacts();
}

/** 只由工具完成和恢复可见触发；请求串行，期间的完成事件合并成下一次。 */
function scheduleArtifactGitRefresh() {
  const current = liveArtifacts.current();
  if (!current || current.finalized || !current.hasBaseline || !state.running
    || current.threadId !== state.threadId || current.turnId !== state.turnId) return;
  if (document.hidden || artifactGitBusy) {
    artifactGitQueued = true;
    return;
  }
  artifactGitBusy = true;
  artifactGitQueued = false;
  void (async () => {
    do {
      artifactGitQueued = false;
      const target = liveArtifacts.current();
      if (!target || target.finalized || !target.hasBaseline || !state.running) break;
      const snapshot = await readGitSnapshot(target.cwd);
      if (snapshot && liveArtifacts.apply(target.token, snapshot)) paintLiveArtifacts(target.turnId);
    } while (artifactGitQueued);
  })().finally(() => {
    artifactGitBusy = false;
    if (artifactGitQueued && !document.hidden) scheduleArtifactGitRefresh();
  });
}

/** 回合结束：用 S1 与提交前的 S0 对账；失败时保留运行中已经确认的视图。 */
async function finishArtifactTurn(turnId) {
  const job = artDock.job;
  const owner = artDock.threadId;
  if (!turnId || !job || job.turnId !== turnId || job.cwd !== state.cwd) return;
  artDock.job = null;
  if (!job.baseline) return;
  const after = await readGitSnapshot(job.cwd);
  if (!after) return;
  if (artDock.threadId !== owner) return; // 期间切换了会话，丢弃这次结果
  const finalizedLive = liveArtifacts.finish(job.token, after);
  const produced = diffGitArtifacts(job.baseline, after, job.cwd);
  if (!produced.length) {
    if (finalizedLive) paintLiveArtifacts(turnId);
    return; // 本轮没有新产物：坞保持上一轮内容（规格 §3.1）
  }
  artDock.turns = pushArtifactTurn(artDock.turns, {
    turnId, at: Date.now(), paths: produced.map((a) => a.abs),
  });
  rebuildArtifactIndex();
  if (state.threadId) LS.set(artStorageKey(state.threadId), artDock.turns);
  artifactVersion++; // 该回合的候选集变了，缓存失效并按需重挂正文链接
  scheduleRelinkTurnArtifacts(turnId);
  refreshArtifacts();
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden) scheduleArtifactGitRefresh();
});

/** 会话内的回合顺序（1-based 轮次只在能对上时显示）。 */
function turnOrdinals() {
  const ids = [];
  for (const id of state.order) {
    const it = state.items.get(id);
    if (!it || !it._turnId) continue;
    if (!ids.includes(it._turnId)) ids.push(it._turnId);
  }
  return ids;
}

function artifactTurnLabel(turnId, at, ordinals) {
  const i = ordinals.indexOf(turnId);
  const round = i >= 0 ? `第 ${i + 1} 轮` : '历史回合';
  if (!at) return round;
  const d = new Date(at);
  if (!Number.isFinite(d.getTime())) return round;
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${round} · ${hh}:${mm}`;
}

/** 有产物的回合，新在前：先按持久化顺序，再补当前窗口里未持久化的回合。 */
function artifactTurnsView() {
  const ordinals = turnOrdinals();
  const out = [];
  const seen = new Set();
  for (const t of artDock.turns) {
    const list = artifactsForTurn(t.turnId).list;
    if (!list.length) continue;
    seen.add(t.turnId);
    out.push({ turnId: t.turnId, at: t.at, label: artifactTurnLabel(t.turnId, t.at, ordinals), list });
  }
  for (let i = ordinals.length - 1; i >= 0; i--) {
    const tid = ordinals[i];
    if (seen.has(tid)) continue;
    const list = artifactsForTurn(tid).list;
    if (!list.length) continue;
    out.push({ turnId: tid, at: 0, label: artifactTurnLabel(tid, 0, ordinals), list });
  }
  return out;
}

function artifactCardHtml(a) {
  const name = a.base || a.rel || a.abs;
  const icon = fileIconParts(name);
  return `<div class="ap-card" data-path="${esc(a.abs)}">
    <button type="button" class="ap-open" title="${esc('在右栏打开 ' + name)}">
      <span class="fp-icon ap-icon" style="color:${esc(icon.color)}" aria-hidden="true">${icon.html}</span>
      <span class="ap-row-name">${esc(name)}</span>
    </button>
    ${openerControlHtml(a.abs, null, name)}
    <button type="button" class="ap-menu-btn mini" title="文件操作" aria-label="${esc('文件操作：' + name)}" aria-haspopup="menu" aria-expanded="false">⋯</button>
  </div>`;
}

/** 会话内去重后的产物总数：tab 上的数字与是否出现 tab 都用它。 */
function artifactTotal() {
  const seen = new Set();
  for (const t of artifactTurnsView()) for (const a of t.list) seen.add(a.abs);
  return seen.size;
}

/** 产物页实际渲染的分组摘要，供右侧步骤条使用。 */
let artifactRailGroups = [];

/** 产物页：按回合倒序分组，组内沿用坞内顺序，同一路径只出现一次。 */
function paintArtifactView() {
  const box = $('#artifact-view');
  if (!box) return;
  if (convoView.mode !== 'artifacts') {
    box.hidden = true;
    artifactRailGroups = [];
    return;
  }
  const turns = artifactTurnsView();
  const seen = new Set();
  const groups = [];
  for (const t of turns) {
    const list = [];
    for (const a of sortArtifactsForDock(t.list)) {
      if (seen.has(a.abs)) continue;
      seen.add(a.abs);
      list.push(a);
    }
    if (list.length) groups.push({ turnId: t.turnId, label: t.label, list });
  }
  artifactRailGroups = groups.map((g) => ({
    turnId: g.turnId,
    label: g.label,
    names: g.list.map((a) => a.base || a.rel || a.abs),
  }));
  box.innerHTML = groups.length
    ? `${groups.map((g) => `<section class="ap-group" data-turn-id="${esc(g.turnId)}">
        <h3 class="ap-group-head">${esc(g.label)}</h3>
        <div class="ap-grid">${g.list.map(artifactCardHtml).join('')}</div>
      </section>`).join('')}
        <p class="ap-hint">产物来自本机工作区，不调用模型</p>`
    : '<div class="ap-empty">还没有产物</div>';
  invalidateRailPositions();
  scheduleRailRender();
}

const scheduleArtifactRefresh = debounce(() => refreshArtifacts(), 120);

/** tab 数字与产物页一起刷新。 */
function refreshArtifacts() {
  paintAgentTabs();
  paintArtifactView();
}

function bindArtifactView() {
  const box = $('#artifact-view');
  if (!box) return;
  box.addEventListener('click', (e) => {
    const direct = e.target.closest('.fileref-open');
    if (direct) {
      e.stopPropagation();
      openWith(direct.dataset.path, currentOpener(direct.dataset.path));
      return;
    }
    const chooser = e.target.closest('.fileref-editor');
    if (chooser) {
      e.stopPropagation();
      const rect = chooser.getBoundingClientRect();
      chooser.setAttribute('aria-expanded', 'true');
      openCtxMenu(rect.left, rect.bottom + 4, editorMenuItems(chooser.dataset.path));
      return;
    }
    const menu = e.target.closest('.ap-menu-btn');
    if (menu) {
      e.stopPropagation();
      const card = menu.closest('.ap-card');
      if (!card || !card.dataset.path) return;
      const rect = menu.getBoundingClientRect();
      menu.setAttribute('aria-expanded', 'true');
      openCtxMenu(rect.left, rect.bottom + 4, fileMenuItems(card.dataset.path));
      return;
    }
    const card = e.target.closest('.ap-card');
    if (card && card.dataset.path) openArtifact(card.dataset.path);
  });
  box.addEventListener('contextmenu', (e) => {
    const card = e.target.closest('.ap-card');
    if (!card || !card.dataset.path) return;
    e.preventDefault();
    openCtxMenuAtEvent(e, card, fileMenuItems(card.dataset.path));
  });
}

/** 链接旁的两个独立动作：主图标直接打开，菜单按钮只选默认应用。 */
const SVG_OPEN_OTHER = '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M9.5 2.5h4v4M13.5 2.5 7.8 8.2M12 9.5v3.2a.8.8 0 0 1-.8.8H3.3a.8.8 0 0 1-.8-.8V4.8a.8.8 0 0 1 .8-.8h3.2"/></svg>';
const SVG_BROWSER = '<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.8"/><path d="M2.2 5.8h11.6M4.4 4.3h.01M6.3 4.3h.01"/></svg>';

function openerControlHtml(path, line, label) {
  const current = currentOpener(path);
  const name = label || fileBaseName(path);
  const lineAttr = line != null ? ` data-line="${Number(line)}"` : '';
  return `<span class="fileref-openers" data-copy-skip="1" data-path="${esc(path)}"${lineAttr}>
    <button type="button" class="fileref-open" data-path="${esc(path)}"${lineAttr} title="${esc(`用 ${openerLabel(current)} 打开 ${name}`)}" aria-label="${esc(`用 ${openerLabel(current)} 打开 ${name}`)}">${openerIcon(current)}</button>
    <button type="button" class="fileref-editor" data-path="${esc(path)}"${lineAttr} title="选择默认打开方式" aria-label="${esc(`选择 ${name} 的默认打开方式`)}" aria-haspopup="menu" aria-expanded="false">${SVG_OPEN_OTHER}</button>
  </span>`;
}

function createFileEditorButton(path, line, label) {
  const host = document.createElement('span');
  host.innerHTML = openerControlHtml(path, line, label);
  return host.firstElementChild;
}

function makeFileRefAnchor(file, label) {
  const a = document.createElement('a');
  a.className = 'fileref';
  a.href = '#';
  a.dataset.path = file.abs;
  a.dataset.rel = file.rel || '';
  if (file.line != null) a.dataset.line = String(file.line);
  if (label != null) a.textContent = label;
  a.title = '在右栏打开';
  return a;
}

/** 行内 code：整段（trim 后）等于产物候选词 + 可选 :line 才算命中。 */
function matchWholeArtifactToken(raw, candidates) {
  for (const c of candidates) {
    if (raw === c.token) return { artifact: c.artifact, line: null };
    if (raw.startsWith(c.token + ':')) {
      const rest = raw.slice(c.token.length + 1);
      if (/^\d{1,6}$/.test(rest)) return { artifact: c.artifact, line: Number(rest) };
    }
  }
  return null;
}

function collectFileRefOccurrences(root, artCandidates) {
  const out = [];
  for (const code of root.querySelectorAll('code')) {
    if (code.closest('pre, a, .code-block-inner, .fileref')) continue;
    const raw = (code.textContent || '').trim();
    if (!raw) continue;
    const hit = artCandidates.length ? matchWholeArtifactToken(raw, artCandidates) : null;
    if (hit) {
      out.push({ kind: 'code', node: code, path: hit.artifact.abs, line: hit.line, artifact: hit.artifact });
      continue;
    }
    const parsed = parseInlineFileRef(raw);
    if (parsed) out.push({ kind: 'code', node: code, path: parsed.path, line: parsed.line });
  }

  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode(node) {
      const parent = node.parentElement;
      if (!parent) return NodeFilter.FILTER_REJECT;
      if (parent.closest('pre, code, a, button, .code-block-inner, .diff, .cmd-card, .artifact-openwith, .fileref-openers, .think-block, .reason-text')) {
        return NodeFilter.FILTER_REJECT;
      }
      return NodeFilter.FILTER_ACCEPT;
    },
  });
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const text = node.nodeValue || '';
    if (!text.trim()) continue;
    const arts = artCandidates.length ? findArtifactSpans(text, artCandidates) : [];
    const merged = arts.map((s) => ({
      start: s.start, end: s.end, path: s.artifact.abs, line: s.line, artifact: s.artifact,
    }));
    for (const span of extractPlainFileRefs(text)) {
      if (arts.some((a) => span.start < a.end && span.end > a.start)) continue;
      merged.push({ start: span.start, end: span.end, path: span.path, line: span.line });
    }
    merged.sort((a, b) => a.start - b.start || (b.end - b.start) - (a.end - a.start));
    let lastEnd = -1;
    for (const span of merged) {
      if (span.start < lastEnd) continue;
      out.push({ kind: 'text', node, ...span });
      lastEnd = span.end;
    }
  }
  return out;
}

const FILE_REF_CACHE_MAX = 2000;

function fileRefCacheKey(path, cwd = state.cwd) {
  return `${cwd || ''}\0${path}`;
}

function scheduleFileLinkify(root, turnId) {
  if (!root) return;
  fileLinkSeq += 1;
  const seq = (root._fileLinkSeq = fileLinkSeq);
  linkifyFileRefs(root, turnId, seq).catch(() => {});
  return seq;
}

async function linkifyFileRefs(root, turnId, seq) {
  if (!root || root._fileLinkSeq !== seq) return;
  const cwd = state.cwd || '';
  const { candidates: artCandidates = [] } = artifactsForTurn(turnId || state.turnId);
  const occurrences = collectFileRefOccurrences(root, artCandidates);
  if (!occurrences.length) return;

  const resolved = new Map();
  const missing = new Map();
  for (const o of occurrences) {
    if (o.artifact) continue;
    const key = fileRefCacheKey(o.path, cwd);
    if (fileRefCache.has(key)) {
      const hit = fileRefCache.get(key);
      if (hit) resolved.set(o.path, hit);
    } else if (cwd && !missing.has(o.path)) {
      missing.set(o.path, { id: o.path, path: o.path });
    }
  }

  if (missing.size) {
    const pending = [...missing.values()];
    for (let i = 0; i < pending.length; i += 200) {
      const chunk = pending.slice(i, i + 200);
      let j;
      try {
        j = await api('/api/files/resolve', { cwd, candidates: chunk });
      } catch {
        return;
      }
      if (!j || !j.ok) return;
      if (root._fileLinkSeq !== seq || !root.isConnected) return;
      const byId = new Map();
      for (const r of Array.isArray(j.results) ? j.results : []) {
        if (r && r.id && r.path) byId.set(r.id, { abs: r.path, rel: r.rel || '' });
      }
      for (const cand of chunk) {
        const hit = byId.get(cand.id) || null;
        fileRefCache.set(fileRefCacheKey(cand.path, cwd), hit);
        if (hit) resolved.set(cand.path, hit);
        if (fileRefCache.size > FILE_REF_CACHE_MAX) fileRefCache.delete(fileRefCache.keys().next().value);
      }
    }
  }
  if (root._fileLinkSeq !== seq || !root.isConnected) return;

  const fileOf = (o) => {
    if (o.artifact) return { abs: o.artifact.abs, rel: o.artifact.rel || '', line: o.line };
    const hit = resolved.get(o.path);
    return hit ? { abs: hit.abs, rel: hit.rel || '', line: o.line } : null;
  };

  for (const o of occurrences) {
    if (o.kind !== 'code') continue;
    const file = fileOf(o);
    if (!file || !o.node.isConnected || o.node.parentElement?.closest('a.fileref')) continue;
    const parent = o.node.parentNode;
    if (!parent) continue;
    const a = makeFileRefAnchor(file, null);
    parent.insertBefore(a, o.node);
    a.appendChild(o.node);
    parent.insertBefore(createFileEditorButton(file.abs, file.line, a.textContent.trim()), a.nextSibling);
  }

  const groups = new Map();
  for (const o of occurrences) {
    if (o.kind !== 'text') continue;
    if (!o.node.isConnected || o.node.parentElement?.closest('a.fileref')) continue;
    if (!groups.has(o.node)) groups.set(o.node, []);
    groups.get(o.node).push(o);
  }
  for (const [node, list] of groups) {
    const text = node.nodeValue || '';
    list.sort((a, b) => a.start - b.start);
    if (!list.some((o) => fileOf(o))) continue;
    const frag = document.createDocumentFragment();
    let last = 0;
    for (const o of list) {
      if (o.start < last) continue;
      if (o.start > last) frag.appendChild(document.createTextNode(text.slice(last, o.start)));
      const label = text.slice(o.start, o.end);
      const file = fileOf(o);
      if (!file) {
        frag.appendChild(document.createTextNode(label));
      } else {
        frag.appendChild(makeFileRefAnchor(file, label));
        frag.appendChild(createFileEditorButton(file.abs, file.line, label));
      }
      last = o.end;
    }
    if (last < text.length) frag.appendChild(document.createTextNode(text.slice(last)));
    node.parentNode.replaceChild(frag, node);
  }
}

function markUnpreviewable(path) {
  if (!path) return;
  unpreviewable.add(path);
}

function openArtifact(path) {
  if (!path) return;
  if (!state.cwd) { toast('先在左侧选一个工作区'); return; }
  openFileViewTab(path);
}

function fileViewErrorHtml(msg, path) {
  const btn = path
    ? ` <button type="button" class="artifact-openwith" data-copy-skip="1" data-path="${esc(path)}" aria-haspopup="menu" aria-expanded="false" title="用其他应用打开">打开方式</button>`
    : '';
  return `<div class="fp-empty">${esc(msg || '读取文件失败')}${btn}</div>`;
}

async function openFileRef(file, line) {
  try {
    const j = await api('/api/open', { path: file, line: Number(line) || 1, cwd: state.cwd });
    toast(j.editor === 'default' ? `已用默认程序打开 ${j.path}` : `已在 ${j.editor} 中打开 ${file}:${line}`, 4000);
  } catch (err) {
    toast(err.message || '打开文件失败');
  }
}

/** Locate the turn that owns a message, so editing can fork right before it. */
async function resolveTurnForItem(item) {
  if (item._turnId) return { turnId: item._turnId, prevTurnId: item._prevTurnId ?? null };
  if (!state.threadId) return null;
  const turns = await fetchAllThreadTurns(state.threadId);
  for (let i = 0; i < turns.length; i++) {
    if ((turns[i].items || []).some((x) => x.id === item.id)) {
      return { turnId: turns[i].id, prevTurnId: i > 0 ? turns[i - 1].id : null };
    }
  }
  return null;
}

async function editAndResend(item) {
  if (state.running) { toast('等当前回合结束再编辑'); return; }
  const text = (item.content || []).filter((c) => c.type === 'text').map((c) => c.text).join('\n');
  if (!text.trim()) { toast('这条消息没有可编辑的文本'); return; }
  if (!state.threadId) return;
  let loc;
  try { loc = await resolveTurnForItem(item); } catch (err) { toast(err.message || '读取会话失败'); return; }
  if (!loc) { toast('找不到这条消息对应的回合'); return; }
  try {
    if (loc.prevTurnId) {
      const j = await api('/api/threads/fork', { threadId: state.threadId, lastTurnId: loc.prevTurnId });
      const id = j.result?.thread?.id;
      if (!id) throw new Error('分叉失败：没有返回新会话');
      await resumeThread(id, { silent: true, keepDraft: true });
    } else {
      // Editing the very first message: start clean instead of forking an empty thread.
      newThread();
    }
    const input = $('#input');
    input.value = text;
    autosize();
    input.focus();
    await send();
    toast('已回到这条消息之前，正在重新发送', 4000);
  } catch (err) {
    if (!err?.cdxBannerShown) toast(err.message || '编辑重发失败');
  }
}

// 会话窗口只渲染最近若干轮，导出/统计这类需要全量的能力必须另取完整历史；
// 再把尚未落库的流式条目补在最后，避免导出时丢掉正在进行的回答。
async function fullSessionItems(id) {
  let turns = [];
  try { turns = await fetchAllThreadTurns(id); } catch { turns = []; }
  if (!turns.length) turns = state.historyTurns || [];
  const items = turns.flatMap((t) => t.items || []);
  if (id === state.threadId) {
    const known = new Set(items.map((it) => it.id));
    for (const itemId of state.order) {
      const it = state.items.get(itemId);
      if (it && !known.has(it.id)) items.push(it);
    }
  }
  return items;
}

async function exportThread(id) {
  let thread;
  if (id === state.threadId) {
    thread = { id, name: state.title, cwd: state.cwd, turns: [{ items: await fullSessionItems(id) }] };
  } else {
    const res = await rpc('thread/read', { threadId: id });
    thread = res.thread || {};
    try { thread.turns = await fetchAllThreadTurns(id); } catch { thread.turns = []; }
  }
  const lines = [`# ${thread.name || 'Codex 会话'}`, '', `- 目录：${thread.cwd || ''}`, `- 会话：${id}`, `- 导出：${new Date().toLocaleString()}`, ''];
  for (const turn of thread.turns || []) {
    for (const it of turn.items || []) {
      if (it.type === 'userMessage') {
        const text = (it.content || []).filter((c) => c.type === 'text').map((c) => c.text).join('\n');
        lines.push('## 你', '', text, '');
      } else if (it.type === 'agentMessage') {
        lines.push('## Codex', '', it.text || '', '');
      } else if (it.type === 'reasoning') {
        const text = [...(it.summary || []), ...(it.content || [])].join('\n');
        if (text) lines.push('<details><summary>思考过程</summary>', '', text, '', '</details>', '');
      } else if (it.type === 'commandExecution') {
        lines.push('### 命令', '', '```bash', it.command || '', '```', '');
        if (it.aggregatedOutput) lines.push('```text', it.aggregatedOutput, '```', '');
      } else if (it.type === 'fileChange') {
        for (const c of it.changes || []) lines.push(`### 文件：${c.path || ''}`, '', '```diff', c.diff || '', '```', '');
      } else if (it.type === 'contextCompaction') {
        lines.push('> 上下文已压缩', '');
      }
    }
  }
  const blob = new Blob([lines.join('\n')], { type: 'text/markdown;charset=utf-8' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = `codex-${id.slice(0, 8)}.md`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
  toast('已导出 Markdown');
}

/* ------------------------------------------------------------------ messages */

let rebuilding = false;

const EMPTY_HTML = `
  <div id="empty" class="empty">
    <div class="mark" aria-hidden="true"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2Q13 11 22 12Q13 13 12 22Q11 13 2 12Q11 11 12 2Z" fill="currentColor" /></svg></div>
    <h2>让 AI 动手</h2>
    <p>在左侧工作区树里选一个目录，然后描述任务。它会读代码、改文件、跑命令，需要权限时先问你。</p>
    <div class="chips">
      <button data-prompt="看一下这个项目，用几句话说明它是做什么的">介绍这个项目</button>
      <button data-prompt="跑一下测试，失败的话帮我修">跑测试并修复</button>
      <button data-prompt="git diff 里有什么改动？帮我 review">Review 改动</button>
    </div>
  </div>`;

function showEmpty() {
  $('#messages').innerHTML = EMPTY_HTML;
  clearMessageNodes();
  updateTurnCount();
  scheduleRailRender();
}

function updateEmpty() {
  const e = $('#empty');
  if (e) e.hidden = state.order.length > 0;
}

function sessionTurnCount() {
  return Math.max((state.historyTurns || []).length, turnGroups().length);
}

// 分支行右侧的「x 轮」，排在用量胶囊前面；新会话没有轮次时不显示。
function updateTurnCount() {
  const n = sessionTurnCount();
  const label = turnCountText(n, hasMoreTurns());
  const el = $('#stat-turns');
  if (el) {
    el.hidden = n < 1;
    const text = el.querySelector('.stat-text');
    if (text) text.textContent = n >= 1 ? `${label} 轮` : '';
  }
  const tabCount = $('#agent-tabs [data-act="tab-main"] .agent-tab-count');
  if (tabCount) {
    tabCount.hidden = n < 1;
    tabCount.textContent = label;
  }
}

function syncHistoryTurns(turns) {
  state.historyTurns = slimTurns(turns);
}

function windowedEntries(turns) {
  const list = Array.isArray(turns) ? turns : [];
  return list.map((turn, i) => ({ turn, prevTurnId: i > 0 ? list[i - 1].id : null }));
}

function windowedTurns() {
  return windowedEntries(state.historyTurns || []);
}

/** 还有更早页，或最新一端被窗口裁剪过：轮次显示都带 `+`。 */
function hasMoreTurns() {
  return !!state.historyCursor || !!state.historyTailTrimmed;
}

function loadEarlierHtml() {
  if (!state.historyCursor) return '';
  const busy = state.historyLoading;
  return `<div class="history-more"><button type="button" class="btn${busy ? ' loading' : ''}" data-load-earlier${busy ? ' disabled' : ''}>${busy ? '加载中…' : `加载更早的 ${HISTORY_PAGE_TURNS} 轮`}</button></div>`;
}

let historyRenderToken = 0;
const RENDER_FRAME_BUDGET_MS = 8;

function cancelHistoryRender() {
  historyRenderToken++;
  rebuilding = false;
}

function perfNow() {
  return typeof performance !== 'undefined' && performance.now ? performance.now() : Date.now();
}

function yieldForRender(fn) {
  if (typeof requestAnimationFrame === 'function' && !document.hidden) requestAnimationFrame(() => fn());
  else setTimeout(fn, 0);
}

function rebuildFromThread(thread, { preserveScroll = false, progressive = false } = {}) {
  closeAgentView();
  state.mergeSig = '';
  const token = ++historyRenderToken;
  const tid = state.threadId;
  const box = $('#messages');
  const wasNearBottom = state.nearBottom;
  const beforeHeight = preserveScroll && box ? box.scrollHeight : 0;
  const beforeTop = preserveScroll && box ? box.scrollTop : 0;
  const rawTurns = Array.isArray(thread.turns) ? thread.turns : [];
  syncHistoryTurns(rawTurns);
  rebuilding = true;
  invalidateRailModel();
  state.items.clear();
  state.absorbed.clear();
  state.order = [];
  if (box) box.innerHTML = '';
  clearMessageNodes();
  if (state.historyCursor && box) box.insertAdjacentHTML('beforeend', loadEarlierHtml());

  const turns = windowedEntries(rawTurns);
  let firstItemNode = null;

  const finish = () => {
    if (token !== historyRenderToken) return;
    rebuilding = false;
    updateEmpty();
    updateTurnCount();
    if (preserveScroll && box) {
      if (wasNearBottom) {
        state.nearBottom = true;
        box.scrollTop = box.scrollHeight;
      } else {
        state.nearBottom = false;
        box.scrollTop = beforeTop;
      }
      updateLatest();
    } else if (!progressive || state.nearBottom) {
      state.nearBottom = true;
      scrollToBottom(true);
    }
    invalidateRailPositions();
    scheduleRailRender();
    scheduleActivityLayout();
    paintAgentTabs();
    scheduleChangesRefresh();
  };

  const renderTurn = (entry) => {
    if (!box) return false;
    const beforeChildren = new Set(box.children);
    const beforeOrderLen = state.order.length;
    const prepended = !!firstItemNode;
    for (const item of entry.turn.items || []) {
      upsertItem(item, { final: item.status !== 'inProgress', turnId: entry.turn.id });
      // Remember where this item sits so "编辑并重发" can fork just before it.
      const stored = state.items.get(item.id);
      if (stored) { stored._turnId = entry.turn.id; stored._prevTurnId = entry.prevTurnId; }
    }
    const addedIds = state.order.slice(beforeOrderLen);
    if (addedIds.length) {
      state.order.splice(beforeOrderLen);
      state.order.unshift(...addedIds);
    }
    const addedNodes = [...box.children].filter((node) => !beforeChildren.has(node));
    if (firstItemNode) {
      for (const node of addedNodes) box.insertBefore(node, firstItemNode);
    }
    if (addedNodes.length) firstItemNode = addedNodes[0];
    return prepended;
  };

  if (!progressive || turns.length <= 1) {
    for (const entry of turns) renderTurn(entry);
    if (preserveScroll && box && !wasNearBottom) {
      box.scrollTop = beforeTop + (box.scrollHeight - beforeHeight);
      state.nearBottom = false;
    }
    finish();
    return;
  }

  // 从最新一轮往旧画：首帧只处理 8ms 预算内的尾部回合并贴底，剩余回合在空闲帧向上补。
  let next = turns.length - 1;
  let firstChunk = true;
  const step = () => {
    if (token !== historyRenderToken || state.threadId !== tid) return;
    const started = perfNow();
    const beforeHeight = box ? box.scrollHeight : 0;
    const beforeTop = box ? box.scrollTop : 0;
    while (next >= 0) {
      renderTurn(turns[next]);
      next--;
      if (perfNow() - started >= RENDER_FRAME_BUDGET_MS) break;
    }
    if (box) {
      if (firstChunk && !preserveScroll) {
        state.nearBottom = true;
        box.scrollTop = box.scrollHeight;
      } else if (state.nearBottom) {
        box.scrollTop = box.scrollHeight;
      } else {
        // 用户已经向上滚动：向上补插旧回合时用高度差抵消，阅读位置不跳。
        box.scrollTop = beforeTop + (box.scrollHeight - beforeHeight);
      }
    }
    firstChunk = false;
    if (next >= 0) {
      yieldForRender(step);
      return;
    }
    finish();
  };
  step();
}

// Merge a freshly fetched latest page into the live view without clearing it.
// 最新页覆盖已加载窗口时按 item id 增量更新/追加；更早的已加载页与游标不动。
function historyItemChanged(prev, item) {
  for (const f of ['text', 'aggregatedOutput', 'status', 'exitCode', 'phase', 'query', 'durationMs', 'command', 'tool', 'nickname', 'agentPath', 'agentThreadId']) {
    if ((item[f] ?? '') !== (prev[f] ?? '')) return true;
  }
  if (JSON.stringify(item.summary || []) !== JSON.stringify(prev.summary || [])) return true;
  if (JSON.stringify(item.content || []) !== JSON.stringify(prev.content || [])) return true;
  if (JSON.stringify(item.changes || []) !== JSON.stringify(prev.changes || [])) return true;
  if (JSON.stringify(item.agentsStates || null) !== JSON.stringify(prev.agentsStates || null)) return true;
  return false;
}

function mergeFromThread(thread, { onlyTurns = null } = {}) {
  const all = Array.isArray(thread.turns) ? thread.turns : [];
  syncHistoryTurns(all);
  const updates = Array.isArray(onlyTurns) ? onlyTurns : all;
  if (!updates.length) return;
  const turnIndex = new Map();
  all.forEach((t, i) => { if (t?.id) turnIndex.set(t.id, i); });
  const box = $('#messages');
  const savedTop = box ? box.scrollTop : 0;
  const wasNearBottom = state.nearBottom;
  rebuilding = true;
  try {
    for (const t of updates) {
      if (!t?.id) continue;
      const idx = turnIndex.has(t.id) ? turnIndex.get(t.id) : all.indexOf(t);
      const prevTurnId = idx > 0 ? all[idx - 1]?.id : null;
      for (const raw of t.items || []) {
        if (!raw?.id) continue;
        const prev = state.items.get(raw.id);
        const item = normalizeThreadItem(raw);
        if (prev && !historyItemChanged(prev, item)) continue;
        upsertItem(raw, { final: item?.status !== 'inProgress', turnId: t.id });
        const stored = state.items.get(raw.id);
        if (stored) { stored._turnId = t.id; stored._prevTurnId = prevTurnId; }
      }
    }
  } finally {
    rebuilding = false;
  }
  if (box) box.scrollTop = wasNearBottom ? box.scrollHeight : savedTop;
  updateEmpty();
  updateTurnCount();
  invalidateRailPositions();
  scheduleRailRender();
  scheduleActivityLayout();
  paintAgentTabs();
  scheduleChangesRefresh();
}

function mergeItem(prev, item, final) {
  if (!prev) {
    const copy = { ...item };
    if (item.type === 'reasoning') {
      copy.summaryText = (item.summary || []).join('\n');
      copy.contentText = (item.content || []).join('\n');
    }
    if (item.type === 'commandExecution') {
      const trimmed = trimCommandOutput(item.aggregatedOutput || '', { omitted: item._outputOmitted || 0 });
      copy.aggregatedOutput = trimmed.text;
      copy._outputOmitted = trimmed.omitted;
    }
    copy._streaming = item.status === 'inProgress' || (final === false && item.type === 'agentMessage');
    return copy;
  }
  const next = { ...prev, ...item };
  if (item.type === 'agentMessage') {
    const a = prev.text || '';
    const b = item.text || '';
    next.text = b.length >= a.length ? b : a;
  }
  if (item.type === 'commandExecution') {
    const a = prev.aggregatedOutput || '';
    const b = item.aggregatedOutput || '';
    const picked = b.length >= a.length ? b : a;
    const trimmed = trimCommandOutput(picked, {
      omitted: picked === a && a.length ? (prev._outputOmitted || 0) : (item._outputOmitted || 0),
    });
    next.aggregatedOutput = trimmed.text;
    next._outputOmitted = trimmed.omitted;
  }
  if (item.type === 'reasoning') {
    const s = (item.summary || []).join('\n');
    const c = (item.content || []).join('\n');
    next.summaryText = s.length >= (prev.summaryText || '').length ? s : prev.summaryText;
    next.contentText = c.length >= (prev.contentText || '').length ? c : prev.contentText;
  }
  if (item.status && item.status !== 'inProgress') next._streaming = false;
  if (final) next._streaming = false;
  return next;
}


/* --------------------------------------------------------------- 团队（子智能体） */

const teamPaintTimers = new Map();

function teamBlockFor(turnId, create) {
  const scope = turnId || state.turnId || 'current';
  const id = 'team:' + scope;
  let block = state.items.get(id);
  if (!block && create) {
    block = { id, type: 'team', turnId: turnId || state.turnId || '', members: new Map(), cards: [] };
    state.items.set(id, block);
    state.order.push(id);
    if (paintSuspended()) {
      markPendingPaint(id);
    } else {
      const node = document.createElement('div');
      node.className = 'item team';
      node.dataset.id = id;
      registerMessageNode(id, node);
      $('#messages').appendChild(node);
      updateEmpty();
      paintTeam(block, true);
    }
  }
  return block;
}

function absorbTeamItem(item, { final = false, turnId = null } = {}) {
  const block = teamBlockFor(turnId, true);
  if (!block) return;
  const now = Date.now();
  if (item.type === 'subAgentActivity') {
    if (!item.agentThreadId) return;
    const member = reduceActivity(block.members.get(item.agentThreadId), item, now);
    if (member) {
      block.members.set(member.threadId, member);
      state.absorbed.set(item.id, block.id);
    }
  } else {
    reduceCollab(block.members, item, now);
    state.absorbed.set(item.id, block.id);
    const idx = block.cards.findIndex((c) => c.id === item.id);
    if (idx >= 0) block.cards[idx] = { ...block.cards[idx], ...item, _final: final };
    else block.cards.push({ ...item, _final: final });
  }
  scheduleTeamPaint(block);
  scheduleActivityLayout();
  if (!rebuilding) scheduleScroll();
}

function scheduleTeamPaint(block) {
  if (teamPaintTimers.has(block.id)) return;
  const t = setTimeout(() => {
    teamPaintTimers.delete(block.id);
    const cur = state.items.get(block.id);
    if (!cur) return;
    if (paintSuspended()) { markPendingPaint(cur.id); return; }
    paintTeam(cur);
  }, 60);
  teamPaintTimers.set(block.id, t);
}

function teamCardName(block, card, threadId) {
  const ref = (card.receiverAgents || []).find((r) => (r.threadId || r.thread_id) === threadId);
  const nick = ref ? (ref.agentNickname || ref.agent_nickname) : '';
  const member = block.members.get(threadId);
  return agentDisplayName({ nickname: nick || member?.name, agentPath: member?.agentPath, threadId });
}

function collabTargetsHtml(block, card) {
  // 0.175 的 wait 卡片经常不给 receiverThreadIds / agentsStates，
  // 这时退回当前团队块里的成员，至少能看到「等的是谁、现在什么状态」。
  const explicit = card.receiverThreadIds || [];
  const ids = explicit.length
    ? explicit
    : (toolMeta(card.tool).kind === 'wait' ? [...block.members.keys()] : []);
  if (!ids.length) return '';
  const rows = ids.map((tid) => {
    const member = block.members.get(tid);
    const st = member?.status || card.agentsStates?.[tid]?.status || '';
    const msg = member?.message || card.agentsStates?.[tid]?.message || '';
    const name = teamCardName(block, card, tid);
    if (!msg) return `<div class="collab-target"><span class="agent-dot" data-status="${esc(st)}"></span><span class="collab-target-name">${esc(name)}</span><span class="spacer"></span><span class="collab-target-state">${esc(memberStatusLabel(st || 'running'))}</span></div>`;
    return `<div class="collab-target"><span class="agent-dot" data-status="${esc(st)}"></span><span class="collab-target-name">${esc(name)}</span><span class="spacer"></span><span class="collab-target-state">${esc(memberStatusLabel(st || 'completed'))}</span></div>
      <div class="collab-report md">${renderMarkdown(msg)}</div>`;
  });
  return `<div class="collab-targets">${rows.join('')}</div>`;
}

function collabCardHtml(block, card) {
  const meta = toolMeta(card.tool);
  const status = card.status || 'inProgress';
  const cls = statusClass(status);
  const open = isOpen('collab:' + card.id, false);
  const dur = durationText(Number(card.completedAtMs) - Number(card.startedAtMs));
  const targets = (card.receiverThreadIds?.length ? card.receiverThreadIds : [...block.members.keys()]);
  const names = targets.map((tid) => teamCardName(block, card, tid));
  let title = meta.label;
  if (meta.kind === 'wait') {
    title = names.length ? `等待 ${names.length} 个子智能体` : '等待子智能体';
  } else if (names.length) {
    title = `${meta.label} · ${names.join('、')}`;
  }

  const promptFirst = String(card.prompt || '').split('\n').find((l) => l.trim()) || '';
  const metaBits = [];
  if (card.model) metaBits.push(card.model);
  if (card.reasoningEffort) metaBits.push(card.reasoningEffort);
  if (dur) metaBits.push(dur);

  let body = '';
  if (open) {
    const parts = [];
    if (card.prompt) parts.push(`<div class="collab-prompt">${esc(card.prompt)}</div>`);
    if (card.tool === 'listAgents') parts.push(`<div class="collab-note">当前成员 ${block.members.size} 个</div>`);
    parts.push(collabTargetsHtml(block, card));
    body = parts.filter(Boolean).join('');
  }

  return `<div class="collab-card" data-id="${esc(card.id)}" data-kind="${esc(meta.kind)}">
    <button type="button" class="collab-head" data-act="collab-toggle" data-id="${esc(card.id)}" aria-expanded="${open}">
      <span class="collab-ico" aria-hidden="true">${esc(meta.icon)}</span>
      <span class="pill ${cls}">${esc(statusLabel(status))}</span>
      <span class="collab-title" title="${esc(card.prompt || '')}">${esc(title)}</span>
      <span class="collab-meta">${esc(metaBits.join(' · '))}</span>
      <span class="spacer"></span>
      <span class="cmd-caret" aria-hidden="true">›</span>
    </button>
    ${body ? `<div class="collab-body">${body}</div>` : ''}
  </div>`;
}

function teamSig(block, open) {
  const members = sortMembers(block.members).map((m) => `${m.threadId}:${m.status}:${m.endedAt}:${m.message ? m.message.length : 0}`).join(',');
  const cards = block.cards.map((c) => `${c.id}:${c.status}:${c._final ? 1 : 0}:${c.agentsStates ? JSON.stringify(c.agentsStates).length : 0}`).join(',');
  return `${open ? 1 : 0}|${members}|${cards}`;
}

function paintTeam(block, force = false) {
  if (paintSuspended()) { markPendingPaint(block.id); return; }
  const node = $(`#messages .item[data-id="${cssEsc(block.id)}"]`);
  if (!node) return;
  const open = isOpen(block.id, true);
  const sig = teamSig(block, open);
  if (!force && node.dataset.sig === sig) return;
  node.dataset.sig = sig;

  const sum = teamSummary(block.members);
  const bits = [];
  if (sum.running) bits.push(`运行中 ${sum.running}`);
  if (sum.completed) bits.push(`完成 ${sum.completed}`);
  if (sum.failed) bits.push(`失败 ${sum.failed}`);
  if (sum.interrupted) bits.push(`已中断 ${sum.interrupted}`);

  const rows = sortMembers(block.members).map((m) => {
    const st = m.status || 'running';
    const name = agentDisplayName({ nickname: m.name, agentPath: m.agentPath, threadId: m.threadId });
    const model = [m.model, m.reasoningEffort].filter(Boolean).join(' · ');
    const dur = Number(m.endedAt) > Number(m.startedAt) ? durationText(Number(m.endedAt) - Number(m.startedAt)) : '';
    return `<button type="button" class="agent-row" data-status="${esc(st)}" style="--depth:${agentDepth(m.agentPath)}"
      data-act="agent-open" data-thread="${esc(m.threadId || '')}" data-name="${esc(name)}" title="查看 ${esc(name)} 的完整过程">
      <span class="agent-dot" aria-hidden="true"></span>
      <span class="agent-name">${esc(name)}</span>
      ${model ? `<span class="agent-model">${esc(model)}</span>` : ''}
      <span class="spacer"></span>
      <span class="agent-state">${esc(memberStatusLabel(st))}${dur ? ` · ${esc(dur)}` : ''}</span>
    </button>`;
  }).join('');

  const cards = block.cards.map((c) => collabCardHtml(block, c)).join('');
  const running = sum.running > 0;

  node.className = 'item team';
  node.innerHTML = `<div class="team-block${running ? ' live' : ''}">
    <button type="button" class="team-head" data-act="team-toggle" data-id="${esc(block.id)}" aria-expanded="${open}">
      <span class="team-badge" aria-hidden="true"></span>
      <span class="team-title">团队 · ${sum.total} 个成员</span>
      <span class="team-meta" role="status" aria-live="polite">${esc(bits.join(' · ') || '暂无活动')}</span>
      <span class="spacer"></span>
      <span class="team-caret" aria-hidden="true">›</span>
    </button>
    ${open ? `<div class="team-body">${rows ? `<div class="agent-rows">${rows}</div>` : ''}${cards ? `<div class="team-cards">${cards}</div>` : ''}</div>` : ''}
  </div>`;
  paintTeamStat();
  paintAgentTabs();
}

function activeTeamCount() {
  if (!state.turnId) return 0;
  let n = 0;
  for (const it of state.items.values()) {
    if (it.type !== 'team') continue;
    if (it.turnId && it.turnId !== state.turnId) continue;
    if (!it.members) continue;
    for (const m of it.members.values()) {
      if (m.status === 'running' || m.status === 'pendingInit') n++;
    }
  }
  return n;
}

function paintTeamStat() {
  const el = $('#stat-team');
  if (!el) return;
  const n = activeTeamCount();
  el.hidden = n <= 0;
  if (n > 0) {
    const t = el.querySelector('.stat-text');
    if (t) t.textContent = `team ×${n}`;
    el.title = `本轮 ${n} 个子智能体正在运行`;
  }
  updateMetaRow();
}


/* --------------------------------------------- 顶部团队栏 + 子智能体只读回放 */

const agentViewer = {
  open: false, threadId: '', name: '', html: '', answer: '', prompt: '', stats: '', error: '',
  loading: false, seq: 0, timer: 0,
};

/** 当前会话里出现过的所有子智能体（多回合合并，同一线程只留一条）。 */
function allTeamMembers() {
  const map = new Map();
  for (const it of state.items.values()) {
    if (it.type !== 'team' || !it.members) continue;
    for (const [tid, m] of it.members) map.set(tid, m);
  }
  return sortMembers(map);
}

function memberOf(threadId) {
  return allTeamMembers().find((m) => m.threadId === threadId) || null;
}

/** 子线程本身不存 spawn 时的那段任务描述，从父线程的协作卡片里补回来。 */
function taskPromptFor(threadId) {
  let fallback = '';
  for (const it of state.items.values()) {
    if (it.type !== 'team' || !it.cards) continue;
    for (const c of it.cards) {
      if (!c.prompt) continue;
      if ((c.receiverThreadIds || []).includes(threadId)) return c.prompt;
      if (!fallback) fallback = c.prompt;
    }
  }
  return '';
}

/** 主智能体 / 子智能体 tab 条 + 切换菜单。
 *  规格：docs/superpowers/specs/2026-12-10-topbar-agent-tabs.md
 *  tab 行在顶栏底部（文档流），菜单是挂在 body 上的单例浮层（fixed），
 *  避免再被 topbar 的 backdrop-filter 层叠上下文压住。 */

const taskFlags = new Map();   // threadId -> thread.status.activeFlags
let taskPollTimer = 0;
let taskMenuEl = null;

function menuOpen() { return isOpen('taskmenu', false); }

/** 带任务标题与实时标志的成员列表。 */
function taskMembers() {
  return allTeamMembers().map((m) => ({
    ...m,
    activeFlags: taskFlags.get(m.threadId) || [],
    taskTitle: taskTitleOf({ ...m, prompt: m.prompt || taskPromptFor(m.threadId) }),
  }));
}

function taskStateOf(member) {
  return taskStatusOf(member, taskFlags.get(member.threadId));
}

function taskProgressText(member, state) {
  const start = Number(member.startedAt) || 0;
  const end = Number(member.endedAt) || 0;
  if (state === 'pending') return '等待启动';
  if (state === 'waiting') return '等待确认';
  if (state === 'running') {
    const dur = start ? durationText(Date.now() - start) : '';
    return dur ? `进行中 · ${dur}` : '进行中';
  }
  const dur = start && end > start ? durationText(end - start) : '';
  return dur ? `用时 ${dur}` : '';
}

/**
 * 顶栏几何写进 CSS 变量，供固定定位的元素对齐：
 *   --topbar-h            顶栏总高，文件栏与移动端浮层从它下面开始；
 *   --topbar-row1-center  第一行（标题行）的垂直中心，右上角
 *                         「设置 / 右侧栏」按钮的 top = 它减半个按钮高。
 * 行中心量 .title-wrap 而不是减 padding 与行高：副标题有无、字号变化都不失准。
 */
function syncTopbarHeight() {
  const barRect = $('#topbar')?.getBoundingClientRect();
  if (!barRect?.height) return;
  document.documentElement.style.setProperty('--topbar-h', Math.round(barRect.height) + 'px');
  const titleRect = $('.title-wrap')?.getBoundingClientRect();
  const center = rowCenterCss(titleRect);
  if (center) document.documentElement.style.setProperty('--topbar-row1-center', center);
  const local = localRowCenterCss(titleRect, barRect);
  if (local) document.documentElement.style.setProperty('--topbar-row1-local', local);
}

function paintAgentTabs() {
  const box = $('#agent-tabs');
  if (!box) return;
  const members = taskMembers();
  const agg = aggregateState(members);
  const has = members.length > 0;
  const open = menuOpen();
  const total = artifactTotal();
  const onArt = convoView.mode === 'artifacts';
  const onFile = convoView.mode === 'file';
  const turns = sessionTurnCount();
  const turnLabel = turnCountText(turns, hasMoreTurns());
  const chatCount = `<span class="agent-tab-count"${turns ? '' : ' hidden'}>${turnLabel}</span>`;
  let dot = '';
  if (agg.tone === 'running') {
    dot = `<span class="agent-dot" data-state="running" title="${agg.running} 个任务运行中" aria-hidden="true"></span>`;
  } else if (agg.tone === 'waiting') {
    dot = `<span class="agent-dot" data-state="waiting" title="${agg.waiting} 个任务等待中" aria-hidden="true"></span>`;
  }
  // 「会话」文字恒定：选中子智能体时不改文案，切换信息交给菜单与回放面包屑
  const chatTab = `<button type="button" class="agent-tab${onArt || onFile ? '' : ' is-active'}" role="tab" data-act="tab-main"
      aria-selected="${onArt || onFile ? 'false' : 'true'}" ${has ? 'aria-haspopup="menu"' : ''} aria-expanded="${open && has}"
      title="${has ? '切换会话 / 子智能体' : '会话'}">
      <span class="agent-tab-text">会话</span>${chatCount}${dot}${has ? '<span class="agent-tab-caret" aria-hidden="true">›</span>' : ''}
    </button>`;
  const artTab = total
    ? `<button type="button" class="agent-tab${onArt ? ' is-active' : ''}" role="tab" data-act="tab-artifacts"
        aria-selected="${onArt ? 'true' : 'false'}" title="产物 ${total} 个">
        <span class="agent-tab-text">产物</span><span class="agent-tab-count">${total}</span>
      </button>`
    : '';
  // 文件预览 / 改动预览标签：排在最前两类标签之后，按打开先后追加，可关闭。
  const fileTabs = convoTabs.list.map((t) => convoTabHtml(t, {
    active: onFile && convoView.fileId === t.id,
  })).join('');
  box.innerHTML = chatTab + artTab + fileTabs;
  box.querySelector('.agent-tab.is-active')?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  syncTopbarHeight();
  if (open) paintTaskMenu();
  scheduleTaskPoll();
}

/* ---------------------------------------------------------------- 菜单浮层 */

function ensureTaskMenu() {
  if (taskMenuEl && document.contains(taskMenuEl)) return taskMenuEl;
  const el = document.createElement('div');
  el.id = 'task-menu';
  el.className = 'task-menu';
  el.setAttribute('role', 'menu');
  el.setAttribute('aria-label', '子智能体任务');
  el.hidden = true;
  el.addEventListener('click', onTaskMenuClick);
  el.addEventListener('keydown', onTaskMenuKey);
  document.body.appendChild(el);
  taskMenuEl = el;
  return el;
}

/** 按 tab 的位置摆菜单：默认右对齐、下方 6px；越界收边或翻到上方。 */
function positionTaskMenu() {
  const el = taskMenuEl;
  const anchor = $('#agent-tabs .agent-tab');
  if (!el) return;
  if (!anchor) { el.hidden = true; return; }
  const r = anchor.getBoundingClientRect();
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  el.hidden = false;
  el.style.left = '';
  el.style.right = '';
  el.style.top = '';
  el.style.width = '';
  if (vw <= 820) {
    el.style.left = '8px';
    el.style.right = '8px';
    el.style.top = Math.round(r.bottom + 6) + 'px';
    return;
  }
  const w = Math.min(340, vw - 16);
  el.style.width = `${w}px`;
  // 默认右对齐到 tab；右对齐会把菜单推到 tab 左边时，改成左对齐，
  // 避免菜单横跨到侧栏上去。
  const rightAligned = r.right - w;
  const left = Math.round(Math.max(8, Math.min(rightAligned >= r.left ? rightAligned : r.left, vw - w - 8)));
  let top = Math.round(r.bottom + 6);
  const h = el.offsetHeight;
  if (h && top + h > vh - 8) top = Math.round(Math.max(8, r.top - h - 6));
  el.style.left = `${left}px`;
  el.style.top = `${top}px`;
}

function paintTaskMenu() {
  const el = ensureTaskMenu();
  const members = taskMembers();
  if (!members.length) { closeTaskMenu({ focus: false }); return; }
  const focused = document.activeElement?.closest?.('.task-item');
  const keep = focused && el.contains(focused) ? focused.dataset.key : '';
  const viewed = agentViewer.open ? agentViewer.threadId : '';
  const mainItem = `<button type="button" role="menuitem" class="task-item${viewed ? '' : ' is-current'}"
      data-act="agent-main" data-key="main" aria-current="${viewed ? 'false' : 'true'}">
      <span class="agent-dot" data-state="done" aria-hidden="true"></span>
      <span class="task-item-main">
        <span class="task-item-title">会话</span>
      </span>
      <span class="task-item-state" data-state="done">${viewed ? '返回' : '当前'}</span>
    </button>`;
  const subItems = members.map((m) => {
    const st = taskStateOf(m);
    const current = !!viewed && m.threadId === viewed;
    return `<button type="button" role="menuitem" class="task-item${current ? ' is-current' : ''}"
      data-act="agent-open" data-key="${esc(m.threadId)}" data-thread="${esc(m.threadId)}" data-name="${esc(m.taskTitle)}"
      data-state="${esc(st)}" aria-current="${current ? 'true' : 'false'}" title="${esc(m.taskTitle)}">
      <span class="agent-dot" data-status="${esc(m.status || '')}" data-state="${esc(st)}" aria-hidden="true"></span>
      <span class="task-item-main">
        <span class="task-item-title">${esc(m.taskTitle)}</span>
        <span class="task-item-meta">${esc(taskProgressText(m, st))}</span>
      </span>
      <span class="task-item-state" data-state="${esc(st)}">${esc(taskStateLabel(st))}</span>
    </button>`;
  }).join('');
  el.innerHTML = `<div class="task-menu-head">
      <span>会话与子智能体</span><span class="task-menu-count">${members.length} 个子智能体</span>
    </div>
    ${mainItem}
    <div class="task-menu-sep" aria-hidden="true"></div>
    ${subItems}`;
  positionTaskMenu();
  if (keep) el.querySelector(`.task-item[data-key="${cssEsc(keep)}"]`)?.focus();
}

function openTaskMenu({ focus = true } = {}) {
  const anchor = $('#agent-tabs .agent-tab');
  if (!anchor || !taskMembers().length) return;
  openState.set('taskmenu', true);
  anchor.setAttribute('aria-expanded', 'true');
  const el = ensureTaskMenu();
  paintTaskMenu();
  if (focus) el.querySelector('.task-item')?.focus();
  scheduleTaskPoll();
}

function closeTaskMenu({ focus = true } = {}) {
  openState.set('taskmenu', false);
  if (taskMenuEl) taskMenuEl.hidden = true;
  const anchor = $('#agent-tabs .agent-tab');
  anchor?.setAttribute('aria-expanded', 'false');
  if (taskPollTimer) { clearTimeout(taskPollTimer); taskPollTimer = 0; }
  if (focus && anchor) anchor.focus();
}

function onTaskMenuClick(e) {
  if (e.target.closest('[data-act="agent-main"]')) {
    closeTaskMenu({ focus: false });
    if (agentViewer.open) closeAgentView();
    return;
  }
  const item = e.target.closest('[data-act="agent-open"]');
  if (!item || !item.dataset.thread) return;
  const { thread, name } = item.dataset;
  closeTaskMenu({ focus: false });
  openAgentView(thread, name);
}

function onTaskMenuKey(e) {
  if (e.key === 'Escape') {
    e.preventDefault();
    e.stopPropagation();
    closeTaskMenu();
    return;
  }
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
  const items = [...(taskMenuEl?.querySelectorAll('.task-item') || [])];
  if (!items.length) return;
  e.preventDefault();
  const i = items.indexOf(document.activeElement);
  const next = i < 0 ? items[0]
    : items[Math.min(items.length - 1, Math.max(0, i + (e.key === 'ArrowDown' ? 1 : -1)))];
  next.focus();
}

/** 菜单打开且还有在跑的成员时，每 5s 读一次 activeFlags（不拉 turns）。 */
function scheduleTaskPoll() {
  if (taskPollTimer) { clearTimeout(taskPollTimer); taskPollTimer = 0; }
  if (!menuOpen()) return;
  const live = taskMembers().filter((m) => ['running', 'waiting'].includes(taskStateOf(m)));
  if (!live.length) return;
  taskPollTimer = setTimeout(async () => {
    taskPollTimer = 0;
    if (!menuOpen()) return;
    const ids = taskMembers().filter((m) => ['running', 'waiting'].includes(taskStateOf(m))).map((m) => m.threadId);
    await Promise.all(ids.map(async (threadId) => {
      try {
        const res = await rpc('thread/read', { threadId });
        taskFlags.set(threadId, res?.thread?.status?.activeFlags || []);
      } catch { /* 读不到就保持原状 */ }
    }));
    paintAgentTabs();
  }, 5000);
}

/** 切会话 / 新会话时清掉等待标志，避免状态粘住。 */
function clearTaskFlags() {
  taskFlags.clear();
  if (taskPollTimer) { clearTimeout(taskPollTimer); taskPollTimer = 0; }
}

function agentViewStatusText(member) {
  const bits = [];
  if (member) bits.push(memberStatusLabel(member.status || 'running'));
  if (agentViewer.stats) bits.push(agentViewer.stats);
  if (agentViewer.loading) bits.push('加载中…');
  return bits.join(' · ');
}

function paintAgentView() {
  const view = $('#agent-view');
  if (!view) return;
  if (!agentViewer.open) {
    view.hidden = true;
    view.innerHTML = '';
    return;
  }
  view.hidden = false;
  const member = memberOf(agentViewer.threadId);
  const task = agentViewer.prompt
    ? `<div class="av-msg user"><div class="av-role">任务</div><div class="av-text">${esc(agentViewer.prompt).replace(/\n/g, '<br>')}</div></div>`
    : '';
  const answer = agentViewer.answer
    ? `<div class="av-final"><div class="av-final-title">最终答复</div><div class="md">${renderMarkdown(agentViewer.answer)}</div></div>`
    : '';
  let body;
  if (agentViewer.error) {
    body = `<div class="av-empty bad">${esc(agentViewer.error)}</div>`;
  } else if (agentViewer.html) {
    body = agentViewer.html;
  } else {
    body = `<div class="av-empty">${agentViewer.loading ? '加载中…' : '还没有可展示的步骤'}</div>`;
  }
  view.innerHTML = `<div class="av-bar">
      <nav class="av-crumb" aria-label="当前位置">
        <span class="av-crumb-root">会话</span>
        <span class="av-sep" aria-hidden="true">›</span>
        <span class="av-current" title="${esc(agentViewer.threadId)}">${esc(agentViewer.name || '子智能体')}</span>
      </nav>
      <span class="av-meta">${esc(agentViewStatusText(member))}</span>
      <span class="spacer"></span>
      <button type="button" class="mini" data-act="agent-refresh" title="重新读取本地会话">刷新</button>
      <button type="button" class="mini" data-act="agent-back" title="返回会话（Esc）">返回</button>
    </div>
    <div class="av-body">${task}${answer}${body}</div>`;
}

function scheduleAgentPoll() {
  if (agentViewer.timer) { clearTimeout(agentViewer.timer); agentViewer.timer = 0; }
  if (!agentViewer.open) return;
  const member = memberOf(agentViewer.threadId);
  const running = member && (member.status === 'running' || member.status === 'pendingInit');
  if (!running) return;
  agentViewer.timer = setTimeout(() => {
    agentViewer.timer = 0;
    if (document.hidden) { scheduleAgentPoll(); return; }
    refreshAgentView();
  }, 2500);
}

async function refreshAgentView() {
  if (!agentViewer.open) return;
  const tid = agentViewer.threadId;
  const seq = ++agentViewer.seq;
  agentViewer.loading = true;
  paintAgentView();
  try {
    const res = await rpc('thread/read', { threadId: tid, includeTurns: true });
    if (seq !== agentViewer.seq || !agentViewer.open) return;
    const thread = res.thread || {};
    const all = (thread.turns || []).flatMap((t) => t.items || []);
    const final = finalAnswerItem(all);
    // 最终答复已经置顶展示，正文里跳过这一条，避免同一段话出现两次。
    const items = final ? all.filter((x) => x !== final) : all;
    const { html, counts } = transcriptHtml(items);
    agentViewer.html = html;
    agentViewer.answer = finalAnswer(all);
    agentViewer.prompt = taskPromptFor(agentViewer.threadId);
    agentViewer.stats = transcriptStats({ ...counts, agentMessage: Math.max(0, (counts.agentMessage || 0) - (final ? 1 : 0)) });
    // 顶部栏显示的是 agentPath 末段，这里沿用同一个名字；昵称只在没有名字时兜底，
    // 避免同一个子智能体在栏里叫 count_files、进去却叫 Raman。
    if (!agentViewer.name && thread.agentNickname) agentViewer.name = thread.agentNickname;
    agentViewer.error = '';
  } catch (err) {
    if (seq !== agentViewer.seq) return;
    agentViewer.html = '';
    agentViewer.answer = '';
    agentViewer.prompt = '';
    agentViewer.stats = '';
    agentViewer.error = (err && err.message) || '读取子智能体会话失败';
  }
  agentViewer.loading = false;
  paintAgentView();
  paintAgentTabs();
  scheduleAgentPoll();
}

function openAgentView(threadId, name) {
  if (!threadId) return;
  const same = agentViewer.open && agentViewer.threadId === threadId;
  agentViewer.open = true;
  agentViewer.threadId = threadId;
  agentViewer.name = name || (same ? agentViewer.name : '');
  if (!same) {
    agentViewer.html = '';
    agentViewer.answer = '';
    agentViewer.prompt = '';
    agentViewer.stats = '';
    agentViewer.error = '';
    agentViewer.seq++;
  }
  convoView.mode = 'chat';
  applyConvoView();
  paintAgentView();
  paintAgentTabs();
  refreshAgentView();
}

function closeAgentView() {
  if (!agentViewer.open) return;
  agentViewer.open = false;
  agentViewer.seq++;
  if (agentViewer.timer) { clearTimeout(agentViewer.timer); agentViewer.timer = 0; }
  const view = $('#agent-view');
  if (view) { view.hidden = true; view.innerHTML = ''; }
  applyConvoView();
  paintAgentTabs();
  if (state.nearBottom) scrollToBottom();
}

function upsertItem(rawItem, { final = false, turnId = null } = {}) {
  if (!rawItem || !rawItem.id) return;
  invalidateRailModel();
  // 历史记录与 app-server 的字段风格不同（PascalCase/snake_case vs camelCase），
  // 统一在入口归一化一次，后面只处理一种形状。
  const item = normalizeThreadItem(rawItem);
  if (isTeamItem(item)) { absorbTeamItem(item, { final, turnId }); return; }
  const prev = state.items.get(item.id);
  const merged = mergeItem(prev, item, final);
  // 在 merge 之后、首次 paint 之前落定 _turnId：live 与历史回放都据此挂产物链。
  if (turnId && merged._turnId !== turnId) merged._turnId = turnId;
  state.items.set(item.id, merged);
  const turn = merged._turnId || turnId || null;
  if (merged.type === 'fileChange' || merged.type === 'imageGeneration') {
    // 新产物到达：该 turn 的候选集失效，已渲染的最终回复需要重挂链。
    artifactVersion++;
    artifactCache.delete(turn);
    // 产物数量变了：延后一拍刷新 tab 与产物页 —— 此处 state.order 还没 push
    // 这条 item，立即算会得到空集合（第 1 次渲染后 tab 就不出现）。
    scheduleArtifactRefresh();
    if (!rebuilding) scheduleRelinkTurnArtifacts(turn);
  }
  if (!prev) {
    state.order.push(item.id);
    if (paintSuspended()) {
      markPendingPaint(item.id);
    } else {
      const node = document.createElement('div');
      node.className = 'item';
      node.dataset.id = item.id;
      registerMessageNode(item.id, node);
      $('#messages').appendChild(node);
      updateEmpty();
      paintItem(merged, true);
    }
    scheduleActivityLayout();
    if (!rebuilding && merged.type === 'userMessage') {
      scheduleRailRender();
      updateTurnCount();
      autoTitleThread(userTextOf(merged), (merged.content || []).some((part) => part.type !== 'text'));
    }
  } else {
    schedulePaint(merged);
    if (merged.status !== prev?.status || merged._streaming !== prev?._streaming) scheduleActivityLayout();
  }
  if (!rebuilding) scheduleScroll();
  if (!rebuilding && merged.type === 'fileChange') {
    scheduleChangesRefresh();
    scheduleFilesRefresh();
  }
}

function applyDelta(itemId, field, delta, type, tail = false) {
  invalidateRailModel();
  let it = state.items.get(itemId);
  const roleBefore = it ? itemRole(it) : 'skip';
  if (!it) {
    it = { id: itemId, type };
    state.items.set(itemId, it);
    state.order.push(itemId);
    if (paintSuspended()) {
      markPendingPaint(itemId);
    } else {
      const node = document.createElement('div');
      node.className = 'item';
      node.dataset.id = itemId;
      registerMessageNode(itemId, node);
      $('#messages').appendChild(node);
      updateEmpty();
    }
  }
  if (field === 'aggregatedOutput') {
    const capped = appendCommandOutput(it.aggregatedOutput || '', it._outputOmitted || 0, delta || '');
    it.aggregatedOutput = capped.text;
    it._outputOmitted = capped.omitted;
  } else {
    it[field] = (it[field] || '') + (delta || '');
  }
  it._streaming = true;
  schedulePaint(it);
  if (roleBefore === 'skip' && itemRole(it) === 'process') scheduleActivityLayout();
  if (tail) {
    const node = messageNode(itemId)?.querySelector('pre.out');
    if (node) node.scrollTop = node.scrollHeight;
  }
  if (!rebuilding) scheduleScroll();
}

function paintSuspended() {
  return typeof document !== 'undefined' && !!document.hidden;
}

function markPendingPaint(id) {
  if (!id || state.pendingPaintAll) return;
  if (state.pendingPaint.size >= 2000) {
    state.pendingPaintAll = true;
    state.pendingPaint.clear();
    return;
  }
  state.pendingPaint.add(id);
}

function schedulePaint(it) {
  if (paintTimers.has(it.id)) return;
  const t = setTimeout(() => {
    paintTimers.delete(it.id);
    const cur = state.items.get(it.id);
    if (!cur) return;
    if (paintSuspended()) { markPendingPaint(cur.id); return; }
    paintItem(cur);
  }, 60);
  paintTimers.set(it.id, t);
}

/** 后台期间跳过的绘制：回前台后让 DOM 顺序与 state.order 对齐，再分片补画。 */
function reconcileMessageNodes() {
  const box = $('#messages');
  if (!box) return;
  const wanted = new Set(state.order);
  for (const node of [...box.children]) {
    const id = node.dataset && node.dataset.id;
    if (id ? !wanted.has(id) : !node.classList.contains('history-more')) {
      node.remove();
      if (id) messageNodes.delete(id);
    }
  }
  for (const [id, node] of [...messageNodes]) {
    if (!node.isConnected || !wanted.has(id)) messageNodes.delete(id);
  }
  const more = box.querySelector('.history-more');
  let cursor = more ? more.nextSibling : box.firstChild;
  for (const id of state.order) {
    if (!state.items.has(id)) continue;
    let node = messageNode(id);
    if (!node) {
      node = document.createElement('div');
      node.className = 'item';
      node.dataset.id = id;
      registerMessageNode(id, node);
    }
    if (node === cursor) { cursor = cursor.nextSibling; continue; }
    box.insertBefore(node, cursor);
  }
}

function flushPendingPaint() {
  if (paintSuspended()) return;
  if (!state.pendingPaint.size && !state.pendingPaintAll) return;
  const all = state.pendingPaintAll;
  const orderIndex = new Map(state.order.map((id, i) => [id, i]));
  let ids = all ? state.order.slice() : [...state.pendingPaint];
  state.pendingPaint.clear();
  state.pendingPaintAll = false;
  ids.sort((a, b) => (orderIndex.get(a) ?? 1e9) - (orderIndex.get(b) ?? 1e9));
  reconcileMessageNodes();
  let i = 0;
  const step = () => {
    if (paintSuspended()) {
      for (; i < ids.length; i++) markPendingPaint(ids[i]);
      return;
    }
    const started = perfNow();
    while (i < ids.length) {
      const id = ids[i++];
      const it = state.items.get(id);
      if (!it) continue;
      paintItem(it, true);
      if (perfNow() - started >= RENDER_FRAME_BUDGET_MS) break;
    }
    if (i < ids.length) { yieldForRender(step); return; }
    updateEmpty();
    invalidateRailPositions();
    scheduleRailRender();
    scheduleActivityLayout();
    scheduleScroll();
    scheduleChangesRefresh();
  };
  step();
}

function writeStreamingText(el, text) {
  const prev = el._text || '';
  if (text === prev) return;
  if (prev && text.startsWith(prev) && el._streamNode && el._streamNode.parentNode === el) {
    el._streamNode.appendData(text.slice(prev.length));
  } else {
    el.textContent = text;
    el._streamNode = el.firstChild;
  }
  el._text = text;
}

function fillFileDiff(row) {
  if (!row || row.dataset.diffRendered === '1') return;
  const it = state.items.get(row.dataset.item);
  const c = it?.changes?.[Number(row.dataset.ci)];
  const wrap = row.querySelector('.diff-wrap');
  if (!wrap) return;
  wrap.innerHTML = renderDiff(c?.diff || '');
  row.dataset.diffRendered = '1';
}

function paintItem(it, force = false) {
  if (paintSuspended()) { markPendingPaint(it.id); return; }
  const node = messageNode(it.id);
  if (!node) return;
  switch (it.type) {
    case 'team': {
      paintTeam(it, force);
      break;
    }
    case 'userMessage': {
      node.className = 'item user';
      const content = it.content || [];
      const text = content.filter((c) => c.type === 'text').map((c) => c.text).join('\n');
      const media = content.filter((c) => c.type !== 'text').map(userMediaHtml).join('');
      node.innerHTML = `<div class="msg-role">You <button type="button" class="mini edit-msg" data-edit-msg title="回到这条消息之前并重新发送">编辑</button></div><div class="msg-body">${esc(text).replace(/\n/g, '<br>')}${media}</div>`;
      break;
    }
    case 'agentMessage': {
      node.className = 'item agent' + (isCommentary(it.phase) ? ' commentary' : '');
      const text = it.text || '';
      if (hasThinkMarkup(text)) { paintAgentThink(it, node, text); break; }
      if (node.dataset.thinkShape) { delete node.dataset.thinkShape; node.innerHTML = ''; }
      let body = node.querySelector('.msg-body');
      if (!body) {
        node.innerHTML = `<div class="msg-role">AI <button type="button" class="mini copy-msg" data-copy-msg title="复制这条消息">复制</button></div><div class="msg-body md"></div>`;
        body = node.querySelector('.msg-body');
      }
      if (it._streaming) {
        // 流式阶段只向同一个文本节点追加尾巴，避免整段重写造成 O(n²) 文本布局。
        body.classList.add('streaming');
        writeStreamingText(body, text);
      } else {
        const wasStreaming = body.classList.contains('streaming');
        body.classList.remove('streaming');
        if (body._text !== text || wasStreaming) {
          body.innerHTML = markdownHtml(it.id, text, it.phase);
          if (!isCommentary(it.phase)) scheduleFileLinkify(body, it._turnId || state.turnId);
          highlightRenderedCode(body);
          body._text = text;
          body._streamNode = null;
        }
      }
      break;
    }
    case 'reasoning': {
      paintReasoning(it, node);
      break;
    }
    case 'commandExecution': {
      node.className = 'item cmd';
      const st = it.status || 'inProgress';
      const cls = st === 'completed' ? 'ok' : st === 'failed' || st === 'declined' ? 'bad' : 'wait';
      const label = { inProgress: '运行中', completed: '完成', failed: '失败', declined: '已拒绝' }[st] || st;
      const running = st === 'inProgress';
      const dur = it.durationMs != null ? `${(it.durationMs / 1000).toFixed(1)}s` : '';
      const out = it.aggregatedOutput || '';
      const MAX = 150000;
      const viewOmitted = out.length > MAX ? out.length - MAX : 0;
      const totalOmitted = (it._outputOmitted || 0) + viewOmitted;
      const shown = totalOmitted > 0
        ? `…（前 ${totalOmitted} 字符已省略）\n` + out.slice(-Math.min(out.length, MAX))
        : out;
      const lines = shown ? shown.split('\n') : [];
      const cmdOpen = isOpen(`cmd:${it.id}`, running);
      const cwdKey = (p) => String(p || '').replace(/^file:\/\//, '').replace(/\/+$/, '');
      const cmdCwd = String(it.cwd || '');
      const showCwd = cmdCwd && cwdKey(cmdCwd) !== cwdKey(state.cwd);

      const stats = [`输出 ${lines.length} 行`];
      if (it.exitCode != null) stats.push(`exit ${it.exitCode}`);
      if (dur) stats.push(dur);
      const statsText = stats.join(' · ');

      const streamingPre = it._streaming ? node.querySelector('.card .out') : null;
      if (streamingPre) {
        // 输出流式增长时只更新 <pre> 的纯文本，避免每秒重排整张卡片
        const tail = out.slice(-60000);
        if (streamingPre.textContent !== tail) {
          streamingPre.textContent = tail;
          streamingPre.scrollTop = streamingPre.scrollHeight;
        }
        const statsEl = node.querySelector('.card .cmd-stats');
        if (statsEl && statsEl.textContent !== statsText) statsEl.textContent = statsText;
        return;
      }

      const visualLines = running ? lines.slice(-300) : lines;
      const outHtml = visualLines.length
        ? `<pre class="out ansi">${ansiToHtml(visualLines.join('\n'))}</pre>`
        : `<div class="cmd-empty">${running ? '运行中…' : '没有输出'}</div>`;
      const detailHtml = cmdOpen
        ? `<div class="cmd-detail">${showCwd ? `<div class="cmd-meta">${esc(cmdCwd)}</div>` : ''}<div class="cmd-full">${esc(commandText(it))}</div>${outHtml}</div>`
        : '';
      node.innerHTML = `<div class="card cmd-card" data-for="${esc(it.id)}">
        <div class="card-head cmd-head"><span class="pill ${cls}">${esc(label)}</span><span class="cmd-title" title="${esc(commandIntent(it))}">${esc(commandIntent(it))}</span><span class="cmd-inline" title="${esc(commandText(it))}">${esc(commandText(it))}</span><span class="meta cmd-stats">${esc(statsText)}</span><button type="button" class="mini copy-card" data-copy-card title="复制命令和输出">复制</button><button type="button" class="cmd-toggle" data-act="cmd-toggle" data-id="cmd:${esc(it.id)}" data-item-id="${esc(it.id)}" aria-expanded="${cmdOpen}" title="${cmdOpen ? '收起' : '展开完整命令和输出'}"><span class="cmd-caret" aria-hidden="true">›</span></button></div>
        ${detailHtml}
      </div>`;
      break;
    }
    case 'fileChange': {
      node.className = 'item file';
      const st = it.status || 'inProgress';
      const cls = st === 'completed' ? 'ok' : st === 'failed' ? 'bad' : 'wait';
      const changes = it.changes || [];
      const rows = changes.map((c, i) => {
        const kind = typeof c.kind === 'string' ? c.kind : (c.kind?.type || 'update');
        const open = isOpen(it.id + ':' + i, changes.length <= 2);
        return `<details class="file-row" ${open ? 'open' : ''} data-id="${esc(it.id)}:${i}" data-item="${esc(it.id)}" data-ci="${i}" data-path="${esc(c.path || '')}">
          <summary><span class="pill">${esc(kind)}</span><span class="file-name">${esc(c.path || '')}</span></summary>
          <div class="diff-wrap"></div>
        </details>`;
      }).join('');
      node.innerHTML = `<div class="card">
        <div class="card-head"><span class="pill ${cls}">${esc(st === 'inProgress' ? '写入中' : st === 'completed' ? '已写入' : st)}</span><span class="grow">${changes.length} 个文件改动</span></div>
        ${rows || '<div class="tool-body">没有拿到改动内容</div>'}
      </div>`;
      for (const row of node.querySelectorAll('details.file-row[open]')) fillFileDiff(row);
      break;
    }
    case 'plan': {
      node.className = 'item plan';
      node.innerHTML = `<div class="card"><div class="card-head"><span class="grow">计划</span></div>${planHtml(it.text || '')}</div>`;
      break;
    }
    case 'mcpToolCall':
    case 'dynamicToolCall': {
      node.className = 'item tool';
      const ok = it.status === 'completed' || it.success === true;
      const name = it.tool || it.name || '工具';
      const server = it.server ? `${it.server} · ` : '';
      const body = JSON.stringify(it.result ?? it.arguments ?? it.error ?? {}, null, 2);
      const canFold = activityEnabled();
      const open = !canFold || isOpen('tool:' + it.id, false);
      const brief = body.replace(/\s+/g, ' ').slice(0, 80);
      node.innerHTML = `<div class="card" data-for="${esc(it.id)}">
        <div class="card-head"><span class="pill ${ok ? 'ok' : ''}">${esc(it.status || (ok ? 'ok' : '…'))}</span><span class="grow">${esc(server + name)}</span><span class="meta tool-brief" title="${esc(brief)}">${esc(brief)}</span><button type="button" class="mini copy-card" data-copy-card title="复制">复制</button>${canFold ? `<button type="button" class="cmd-toggle" data-act="tool-toggle" data-id="${esc(it.id)}" aria-expanded="${open}" title="${open ? '收起' : '展开工具结果'}"><span class="cmd-caret" aria-hidden="true">›</span></button>` : ''}</div>
        ${open ? `<div class="tool-body">${esc(body.slice(0, 6000))}</div>` : ''}
      </div>`;
      break;
    }
    case 'webSearch': {
      node.className = 'item tool';
      const results = Array.isArray(it.results) ? it.results.slice(0, 8) : [];
      const canFold = activityEnabled();
      const open = !canFold || isOpen('search:' + it.id, false);
      node.innerHTML = `<div class="card"><div class="card-head"><span class="grow">联网搜索：${esc(it.query || '')}</span><span class="meta">${results.length} 条结果</span>${canFold ? `<button type="button" class="cmd-toggle" data-act="search-toggle" data-id="${esc(it.id)}" aria-expanded="${open}" title="${open ? '收起结果' : '展开搜索结果'}"><span class="cmd-caret" aria-hidden="true">›</span></button>` : ''}</div>
        ${open ? results.map((r) => `<div class="search-hit"><a href="${esc(r.url || '#')}" target="_blank" rel="noopener noreferrer">${esc(r.title || r.url || '')}</a></div>`).join('') : ''}
      </div>`;
      break;
    }
    case 'imageView':
    case 'ImageView': {
      node.className = 'item image-view';
      const rawPath = String(it.path || '');
      let label = rawPath.replace(/^file:\/\//i, '');
      try { label = decodeURIComponent(label); } catch { /* keep raw */ }
      const name = baseName(label) || '图片';
      const url = rawPath ? localImageUrl(rawPath) : '';
      node.innerHTML = rawPath
        ? `<div class="card image-view-card"><div class="card-head"><span class="pill">图片</span><span class="grow image-name" title="${esc(rawPath)}">${esc(name)}</span></div><img class="msg-img" src="${esc(url)}" alt="${esc(name)}" data-full="${esc(url)}" loading="lazy"></div>`
        : `<div class="card"><div class="card-head"><span class="grow">图片</span></div><div class="tool-body">图片路径缺失</div></div>`;
      break;
    }
    case 'systemError': {
      node.className = 'item error';
      node.innerHTML = `<div class="card"><div class="card-head">出错了</div><div class="tool-body">${esc(it.message || '')}</div></div>`;
      break;
    }
    case 'systemNote': {
      node.className = 'item note';
      node.innerHTML = `<div class="note-line">${esc(it.message || '')}</div>`;
      break;
    }
    case 'contextCompaction': {
      node.className = 'item note';
      const started = Number(it.startedAtMs || 0);
      const done = Number(it.completedAtMs || 0);
      const sec = started && done > started ? ` · ${((done - started) / 1000).toFixed(1)}s` : '';
      const label = done || !started ? '上下文已压缩' : '正在压缩上下文…';
      node.innerHTML = `<div class="note-line">${label}${sec}</div>`;
      if (state.compactFallback) { clearTimeout(state.compactFallback); state.compactFallback = 0; }
      break;
    }
    default: {
      node.className = 'item tool';
      node.innerHTML = `<div class="card"><div class="card-head"><span class="grow">${esc(it.type || '事件')}</span></div>
        <div class="tool-body">${esc(JSON.stringify(it).slice(0, 1500))}</div></div>`;
    }
  }
}

// 正文里夹带 ` thinking…` 时：思考折叠在上、回答在下，避免把思维链当最终回答。
function paintAgentThink(it, node, text) {
  const t = splitThink(text);
  const showThink = isOpen('think:' + it.id, false);
  const streaming = !!it._streaming;
  const chars = thinkChars(t.thinking);
  const shape = `${showThink ? 1 : 0}${streaming ? 1 : 0}${t.hasThink ? 1 : 0}${t.answer ? 1 : 0}`;
  const preview = streaming && !showThink ? thinkPreview(t.thinking) : '';

  // 结构不变时只改文本，避免流式阶段每秒几十次重排整段 markdown。
  if (node.dataset.thinkShape === shape && node.querySelector('.msg-body')) {
    const live = node.querySelector('.think-live');
    if (live && live.textContent !== t.thinking) live.textContent = t.thinking;
    const ans = node.querySelector('.answer-live');
    if (ans && ans.textContent !== t.answer) ans.textContent = t.answer;
    const pl = node.querySelector('.think-preview');
    if (pl && pl.textContent !== preview) pl.textContent = preview;
    const cn = node.querySelector('.think-chars');
    if (cn) cn.textContent = `${chars} 字`;
    return;
  }
  node.dataset.thinkShape = shape;

  const thinkBody = showThink
    ? `<div class="think-body">${streaming
        ? `<div class="reason-text think-live">${esc(t.thinking)}</div>`
        : `<div class="md">${markdownHtml(it.id, t.thinking, 'think')}</div>`}</div>`
    : (preview ? `<div class="think-preview">${esc(preview)}</div>` : '');
  const answer = t.answer
    ? (streaming
      ? `<div class="answer-text answer-live">${esc(t.answer)}</div>`
      : `<div class="md answer-md">${markdownHtml(it.id, t.answer, (it.phase || '') + ':answer')}</div>`)
    : '';

  node.innerHTML = `<div class="msg-role">AI <button type="button" class="mini copy-msg" data-copy-msg title="复制这条消息">复制</button></div>
    <div class="msg-body">
      ${t.hasThink ? `<div class="think-block">
        <button type="button" class="think-head" data-act="think-toggle" data-id="${esc(it.id)}" aria-expanded="${showThink}">
          <span class="think-label">✦ ${streaming ? '思考中…' : '思考过程'}</span>
          <span class="pill think-chars">${chars} 字</span>
          <span class="spacer"></span>
          <span class="reason-act">${showThink ? '收起' : '展开'}</span>
        </button>
        ${thinkBody}
      </div>` : ''}
      ${answer}
    </div>`;
  if (!streaming) {
    const body = node.querySelector('.msg-body');
    // 只对回答容器挂文件链接，避免把思考块里的文件名也变成链接。
    const answer = node.querySelector('.answer-md');
    if (answer && !isCommentary(it.phase)) scheduleFileLinkify(answer, it._turnId || state.turnId);
    highlightRenderedCode(body);
  }
}

function lastLine(text, max = 120) {
  const lines = String(text || '').split('\n').map((l) => l.trim()).filter(Boolean);
  const tail = lines.length ? lines[lines.length - 1] : '';
  return tail.length > max ? tail.slice(0, max) + '…' : tail;
}

function reasoningDuration(it) {
  const start = Number(it.startedAtMs || 0);
  const end = Number(it.completedAtMs || 0);
  if (start && end > start) return durationText(end - start);
  return '';
}

// 思考块：摘要 / 原始思维链分段；流式时不整段重排。
function paintReasoning(it, node) {
  const view = reasoningView(it);
  if (view.empty) {
    node.hidden = true;
    node.className = 'item reason';
    node.innerHTML = '';
    delete node.dataset.shape;
    delete node.dataset.sig;
    return;
  }
  node.hidden = false;
  node.className = 'item reason';
  const open = isOpen(it.id, false);
  const live = !!it._streaming;
  const chars = view.summary.length + view.content.length;
  const dur = reasoningDuration(it);
  const meta = [dur, `${fmtNum(chars)} 字`].filter(Boolean).join(' · ');
  const label = `${live ? '思考中…' : '思考完成'}${meta ? ` · ${meta}` : ''}`;
  const shape = `${open ? 1 : 0}${live ? 1 : 0}`;
  const sig = `${view.hasSummary ? 1 : 0}${view.hasContent ? 1 : 0}`;

  if (node.querySelector('.reason-box') && node.dataset.shape === shape && node.dataset.sig === sig) {
    const labelEl = node.querySelector('.reason-head .reason-label');
    if (labelEl && labelEl.textContent !== label) labelEl.textContent = label;
    if (open) {
      const t = view.content || view.summary;
      const el = node.querySelector('.reason-live');
      if (el && el.textContent !== t) {
        el.textContent = t;
        const box = el.closest('.reason-body');
        if (box && state.nearBottom) box.scrollTop = box.scrollHeight;
      }
    } else if (live) {
      const p = node.querySelector('.reason-preview');
      const preview = lastLine(view.content || view.summary);
      if (p && p.textContent !== preview) p.textContent = preview;
    }
    return;
  }

  const section = (title, text, streaming) => `<div class="reason-sec">
      <div class="reason-sec-title">${esc(title)}</div>
      ${streaming ? `<div class="reason-text reason-live">${esc(text)}</div>` : `<div class="md">${markdownHtml(it.id, text, 'reason:' + title)}</div>`}
    </div>`;
  let body = '';
  if (open) {
    const parts = [];
    if (view.hasSummary) parts.push(section('摘要', view.summary, live && !view.hasContent));
    if (view.hasSummary && view.hasContent) parts.push('<hr class="reason-hr">');
    if (view.hasContent) parts.push(section('原始思维链', view.content, live));
    body = `<div class="reason-body">${parts.join('')}</div>`;
  }
  const preview = live && !open ? lastLine(view.content || view.summary) : '';

  node.innerHTML = `<div class="reason-box">
    <button type="button" class="reason-head" data-act="toggle" data-id="${esc(it.id)}" aria-expanded="${open}">
      <span class="reason-label">✦ ${esc(label)}</span>
      <span class="spacer"></span>
      <span class="reason-act">${open ? '收起' : '展开'}</span>
    </button>
    ${preview ? `<div class="reason-preview">${esc(preview)}</div>` : ''}
    ${body}
  </div>`;
  node.dataset.shape = shape;
  node.dataset.sig = sig;
}

/* ------------------------------------------------------------ 「过程」分组 */

let activitySig = '';
let activityRaf = 0;
let activityTimer = 0;

function activityEnabled() {
  return LS.get('collapse-activity', true) !== false;
}

function captureActivityAnchor(box) {
  const top = box.getBoundingClientRect().top;
  for (const el of box.children) {
    if (!el.classList?.contains('item') && !el.classList?.contains('history-more')) continue;
    const r = el.getBoundingClientRect();
    if (r.bottom > top + 1) return { el, top: r.top };
  }
  return null;
}

function restoreActivityAnchor(box, anchor) {
  if (!anchor?.el?.isConnected) return;
  const delta = anchor.el.getBoundingClientRect().top - anchor.top;
  if (delta) box.scrollTop += delta;
}

function scheduleActivityLayout() {
  if (activityRaf) return;
  activityRaf = requestAnimationFrame(() => {
    activityRaf = 0;
    layoutActivity();
  });
}

function stopActivityTicker() {
  if (!activityTimer) return;
  clearInterval(activityTimer);
  activityTimer = 0;
}

function startActivityTicker() {
  if (activityTimer) return;
  activityTimer = setInterval(() => {
    if (!document.hidden) paintActivityLive();
  }, 1000);
}

function layoutActivity() {
  const box = $('#messages');
  if (!box) return;
  const heads = Array.from(box.querySelectorAll('.item.activity'));
  if (!activityEnabled()) {
    for (const h of heads) h.remove();
    for (const n of box.querySelectorAll('.item[data-act-off]')) delete n.dataset.actOff;
    activitySig = '';
    stopActivityTicker();
    return;
  }
  const groups = activityGroups(state.order, state.items);
  const tail = state.items.get(state.order[state.order.length - 1]);
  const liveTail = !!state.running && itemRole(tail) !== 'focus';
  const sig = groups.map((g) => `${g.key}:${g.itemIds.length}:${g.itemIds.map((id) => state.items.get(id)?.status || '').join(',')}`).join('|')
    + `|${state.running ? 1 : 0}|${state.order.length}|${liveTail ? 1 : 0}|`
    + Array.from(activityMode, ([k, v]) => `${k}=${v}`).join(',');
  if (sig === activitySig && heads.length === groups.length) {
    paintActivityLive();
    return;
  }
  activitySig = sig;

  const anchor = state.nearBottom ? null : captureActivityAnchor(box);
  const keep = new Set(groups.map((g) => g.key));
  for (const h of heads) {
    if (!keep.has(h.dataset.actGroup)) h.remove();
  }
  const headMap = new Map(
    Array.from(box.querySelectorAll('.item.activity')).map((h) => [h.dataset.actGroup, h]),
  );
  let runningAny = false;

  groups.forEach((g, idx) => {
    const first = messageNode(g.itemIds[0]);
    if (!first) return;
    let head = headMap.get(g.key);
    if (!head) {
      head = document.createElement('div');
      head.className = 'item activity';
      head.dataset.actGroup = g.key;
      head.innerHTML = `<button type="button" class="activity-head" data-act="activity-toggle" data-key="${esc(g.key)}" aria-expanded="false">
        <span class="activity-caret" aria-hidden="true">›</span>
        <span class="activity-dot" data-live="0" aria-hidden="true"></span>
        <span class="activity-label"></span>
        <span class="activity-time" hidden></span>
        <span class="activity-live" hidden></span>
        <span class="activity-fail" hidden></span>
        <span class="spacer"></span>
        <span class="activity-act">展开</span>
      </button>`;
      headMap.set(g.key, head);
    }
    if (head.nextElementSibling !== first) first.parentNode.insertBefore(head, first);

    const items = g.itemIds.map((id) => state.items.get(id)).filter(Boolean);
    const sum = activitySummary(items);
    const mode = activityMode.get(g.key) || 'auto';
    const lastLive = state.running && idx === groups.length - 1 && liveTail;
    const expanded = mode === 'expanded';
    const runningGroup = lastLive && !expanded;
    const active = runningGroup ? activeItem(items) : null;
    const show = expanded
      ? null
      : (runningGroup && mode === 'auto' && active ? new Set([active.id]) : new Set());
    for (const id of g.itemIds) {
      const n = messageNode(id);
      if (!n) continue;
      if (show && !show.has(id)) n.dataset.actOff = '1';
      else delete n.dataset.actOff;
    }
    if (runningGroup) runningAny = true;

    const label = head.querySelector('.activity-label');
    if (label) label.textContent = sum.label;
    const timeEl = head.querySelector('.activity-time');
    const liveEl = head.querySelector('.activity-live');
    if (timeEl) timeEl.hidden = !runningGroup;
    if (liveEl) liveEl.hidden = !runningGroup;
    const failEl = head.querySelector('.activity-fail');
    if (failEl) {
      failEl.hidden = !sum.failed;
      failEl.textContent = sum.failed ? `失败 ${sum.failed}` : '';
    }
    const btn = head.querySelector('.activity-head');
    if (btn) btn.setAttribute('aria-expanded', String(expanded));
    const act = head.querySelector('.activity-act');
    if (act) act.textContent = expanded ? '收起' : '展开';
    const dot = head.querySelector('.activity-dot');
    if (dot) dot.dataset.live = runningGroup ? '1' : '0';
    head.dataset.live = runningGroup ? '1' : '0';
  });

  paintActivityLive();
  if (runningAny) startActivityTicker(); else stopActivityTicker();
  if (anchor) restoreActivityAnchor(box, anchor);
  else if (state.nearBottom) scrollToBottom();
}

function paintActivityLive() {
  if (document.hidden) return;
  const box = $('#messages');
  if (!box) return;
  const groups = activityGroups(state.order, state.items);
  for (const g of groups) {
    const head = box.querySelector(`.item.activity[data-act-group="${cssEsc(g.key)}"]`);
    if (!head || head.dataset.live !== '1') continue;
    const items = g.itemIds.map((id) => state.items.get(id)).filter(Boolean);
    const active = activeItem(items);
    const started = Number(active?.startedAtMs || 0);
    const ms = started > 0 ? Math.max(0, Date.now() - started) : elapsedMs(items, Date.now(), state.turnStartedAt);
    const timeEl = head.querySelector('.activity-time');
    const liveEl = head.querySelector('.activity-live');
    if (timeEl) timeEl.textContent = activityClock(ms);
    if (liveEl) {
      liveEl.textContent = activityStepText({
        running: true,
        active,
        elapsedMs: ms,
        hasOutput: !!(active?.aggregatedOutput || ''),
      });
    }
  }
}

function toggleActivity(key) {
  if (!key) return;
  const cur = activityMode.get(key) || 'auto';
  activityMode.set(key, cur === 'expanded' ? 'collapsed' : 'expanded');
  invalidateRailPositions();
  layoutActivity();
}

function repaintActivityCards() {
  for (const id of state.order) {
    const it = state.items.get(id);
    if (it && (it.type === 'mcpToolCall' || it.type === 'dynamicToolCall' || it.type === 'webSearch')) {
      paintItem(it, true);
    }
  }
}

document.addEventListener('visibilitychange', () => {
  if (!document.hidden) paintActivityLive();
});

function commandText(it) {
  if (Array.isArray(it.command)) return it.command.join(' ');
  return String(it.command || '');
}

function shortenLabel(text, max = 28) {
  const s = String(text || '').replace(/\s+/g, ' ').trim();
  return s.length > max ? s.slice(0, max - 1) + '…' : s;
}

function commandIntent(it) {
  const action = Array.isArray(it.commandActions) ? it.commandActions[0] : null;
  if (action?.type === 'search') {
    const query = shortenLabel(action.query, 26);
    return query ? `搜索「${query}」` : '搜索文件';
  }
  if (action?.type === 'read') {
    const name = action.name || baseName(action.path || '');
    return name ? `读取 ${shortenLabel(name, 30)}` : '读取文件';
  }
  if (action?.type === 'listFiles') {
    const name = action.path ? baseName(action.path) : '';
    return name ? `查看目录 ${shortenLabel(name, 24)}` : '查看目录';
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

function userMediaHtml(c) {
  if (c.type === 'image' && c.url) return `<img class="msg-img" src="${esc(c.url)}" alt="附图" />`;
  if (c.type === 'localImage' && c.path) {
    const name = String(c.path).split('/').pop();
    if (/^[a-f0-9]{64}\.(png|jpg|gif|webp)$/.test(name)) {
      return `<img class="msg-img" src="${withBase(`/api/uploads/${esc(name)}`)}" alt="${esc(name)}" data-full="${withBase(`/api/uploads/${esc(name)}`)}" />`;
    }
    return `<span class="file-chip" title="${esc(c.path)}">🖼 ${esc(name)}</span>`;
  }
  return `<span class="file-chip">${esc(c.type || '附件')}</span>`;
}

function addSystemError(msg) {
  const id = 'err-' + Math.random().toString(36).slice(2);
  upsertItem({ id, type: 'systemError', message: msg }, { final: true });
  scrollToBottom();
}

function addSystemNote(msg) {
  const id = 'note-' + Math.random().toString(36).slice(2);
  upsertItem({ id, type: 'systemNote', message: msg }, { final: true });
  scrollToBottom();
}

function planHtml(text) {
  const lines = String(text).split('\n').filter((l) => l.trim());
  if (!lines.length) return '';
  return `<ul class="plan-list">${lines
    .map((l) => `<li>${esc(l.replace(/^[-*]\s*(\[[ xX]\]\s*)?/, ''))}</li>`)
    .join('')}</ul>`;
}

/* ------------------------------------------------------------------ approvals */

function addPending(r) {
  if (!r || r.id == null) return null;
  // app-server 的 JSON-RPC id 是数字，而 DOM dataset 取出来是字符串。
  // 统一按 String 存 key，否则点审批按钮时 pending.get(rid) 永远取不到。
  const key = String(r.id);
  const entry = {
    id: key,
    method: r.method,
    params: r.params || {},
    threadId: r.threadId || r.params?.threadId || r.params?.conversationId || null,
    ts: r.ts || Date.now(),
  };
  state.pending.set(key, entry);
  return entry;
}

// 完全权限下，命令/文件类审批直接放行；权限申请、用户输入、MCP 表单仍需人工处理。
function autoApprovable(method) {
  return method === 'item/commandExecution/requestApproval'
    || method === 'item/fileChange/requestApproval'
    || method === 'execCommandApproval'
    || method === 'applyPatchApproval';
}

function autoApproveEntry(entry) {
  if (!entry || state.ddPerm?.value !== 'full-access' || !autoApprovable(entry.method)) return false;
  respondEntry(entry, decisionPayload(entry.method, 'accept', entry.params || {}));
  return true;
}

function autoApprovePending() {
  if (state.ddPerm?.value !== 'full-access') return;
  for (const entry of [...state.pending.values()]) autoApproveEntry(entry);
}

function approvalSort(a, b) {
  const ac = a.threadId && a.threadId === state.threadId ? 0 : 1;
  const bc = b.threadId && b.threadId === state.threadId ? 0 : 1;
  return ac - bc || a.ts - b.ts;
}

function threadLabelById(id) {
  if (!id) return '';
  const t = state.threads.find((x) => x.id === id);
  return t ? threadLabel(t) : id.slice(0, 8);
}

function riskTags(cmd) {
  const rules = [
    [/\brm\s+-(?:[a-zA-Z]*r[a-zA-Z]*f|[a-zA-Z]*f[a-zA-Z]*r)/, '递归删除'],
    [/\bsudo\b/, 'sudo'],
    [/curl[^|]*\|\s*(?:ba|z)?sh/, '管道执行'],
    [/\bchmod\s+777\b/, '777 权限'],
    [/\bgit\s+push\b.*--force/, '强制推送'],
    [/\bdd\s+if=/, 'dd 写盘'],
    [/>\s*\/dev\/(?:sd|disk)/, '写设备'],
    [/\bmkfs\./, '格式化'],
    [/\bgit\s+reset\s+--hard\b/, '丢弃改动'],
  ];
  return rules.filter(([re]) => re.test(cmd)).map(([, label]) => label);
}

function commandTextOf(p) {
  return Array.isArray(p.command) ? p.command.join(' ') : String(p.command || '');
}

function paintApprovals() {
  const box = $('#approvals');
  const list = [...state.pending.values()].sort(approvalSort);
  if (!list.length) {
    box.hidden = true;
    box.innerHTML = '';
    return;
  }
  box.hidden = false;
  const more = list.length > 1 ? `<div class="approval-more">${list.length} 个请求待处理</div>` : '';
  box.innerHTML = more + list.map((r) => approvalCard(r, r.threadId === state.threadId)).join('');
  updateTitle();
  const sr = $('#sr-status');
  if (sr) sr.textContent = 'Codex 需要你的确认';
  // If the notice interrupts the current thread, keep the card visible but never
  // steal focus from the composer.
}

function approvalCard(r, isCurrent) {
  const p = r.params || {};
  const threadTag = r.threadId && r.threadId !== state.threadId
    ? `<span class="pill warn">其它会话 · ${esc(threadLabelById(r.threadId))}</span>`
    : '';
  const head = (title) => `<div class="approval-head"><h4>${esc(title)}</h4>${threadTag}</div>`;

  if (r.method === 'item/commandExecution/requestApproval' || r.method === 'execCommandApproval') {
    const cmd = commandTextOf(p);
    const risks = riskTags(cmd);
    const amendment = Array.isArray(p.proposedExecpolicyAmendment) && p.proposedExecpolicyAmendment.length
      ? `<button type="button" class="btn" data-decision="amend">始终允许此命令</button>` : '';
    return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="命令执行审批" tabindex="-1">
      ${head('需要批准：执行命令')}
      ${risks.length ? `<div class="risk">⚠ 高风险：${risks.map(esc).join('、')}</div>` : ''}
      <pre class="cmd-line">${esc(cmd)}</pre>
      ${p.cwd ? `<div class="cmd-meta">${esc(Array.isArray(p.cwd) ? p.cwd.join(' ') : p.cwd)}</div>` : ''}
      ${p.reason ? `<div class="reason">${esc(p.reason)}</div>` : ''}
      <div class="approval-actions">
        <button type="button" class="btn primary" data-decision="accept">允许一次</button>
        ${amendment}
        <button type="button" class="btn" data-decision="session">本会话都允许</button>
        <button type="button" class="btn danger" data-decision="decline">拒绝</button>
        <button type="button" class="btn ghost" data-decision="cancel">取消本回合</button>
      </div>
    </div>`;
  }

  if (r.method === 'item/fileChange/requestApproval' || r.method === 'applyPatchApproval') {
    const item = state.items.get(p.itemId);
    const changes = item?.changes || [];
    const paths = changes.length
      ? `<ul class="file-list">${changes.slice(0, 8).map((c) => `<li>${esc(c.path || '')}</li>`).join('')}${changes.length > 8 ? `<li>…还有 ${changes.length - 8} 个</li>` : ''}</ul>`
      : '';
    return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="文件修改审批" tabindex="-1">
      ${head('需要批准：修改文件')}
      ${p.reason ? `<div class="reason">${esc(p.reason)}</div>` : '<div class="reason">Codex 想写入工作区文件。</div>'}
      ${paths}
      ${p.grantRoot ? `<div class="cmd-meta">可写根目录：${esc(p.grantRoot)}</div>` : ''}
      <div class="approval-actions">
        <button type="button" class="btn primary" data-decision="accept">允许一次</button>
        <button type="button" class="btn" data-decision="session">本会话都允许</button>
        <button type="button" class="btn danger" data-decision="decline">拒绝</button>
        <button type="button" class="btn ghost" data-decision="cancel">取消本回合</button>
      </div>
    </div>`;
  }

  if (r.method === 'item/permissions/requestApproval') {
    return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="额外权限审批" tabindex="-1">
      ${head('请求额外权限')}
      ${p.reason ? `<div class="reason">${esc(p.reason)}</div>` : ''}
      <pre class="tool-body">${esc(JSON.stringify(p.permissions || {}, null, 2))}</pre>
      <div class="approval-actions">
        <button type="button" class="btn primary" data-perm="turn">仅本回合允许</button>
        <button type="button" class="btn" data-perm="session">本会话允许</button>
        <button type="button" class="btn danger" data-perm="deny">拒绝</button>
      </div>
    </div>`;
  }

  if (r.method === 'item/tool/requestUserInput') {
    const qs = p.questions || [];
    return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="需要你的选择" tabindex="-1">
      ${head('需要你的选择')}
      ${qs.map((q) => `<div class="q" data-qid="${esc(q.id)}">
        ${q.header ? `<div class="q-head">${esc(q.header)}</div>` : ''}
        <div class="q-sub">${esc(q.question || '')}</div>
        ${(q.options || []).map((o) => `<label class="opt"><input type="radio" name="q_${esc(r.id)}_${esc(q.id)}" value="${esc(o.label)}"><span>${esc(o.label)}<span class="opt-desc"> ${esc(o.description || '')}</span></span></label>`).join('')}
        ${q.isOther ? `<input type="text" class="other-input" data-other="${esc(q.id)}" ${q.isSecret ? 'type="password"' : ''} placeholder="其他答案…" aria-label="其他答案">` : ''}
      </div>`).join('')}
      <div class="approval-actions">
        <button type="button" class="btn primary" data-act="submit-input">提交</button>
        <button type="button" class="btn ghost" data-act="skip-input">跳过</button>
      </div>
    </div>`;
  }

  if (r.method === 'mcpServer/elicitation/request') {
    return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="MCP 服务器请求" tabindex="-1">
      ${head(`MCP 服务器请求：${p.serverName || ''}`)}
      <div class="reason">${esc(p.message || '这个请求类型暂不支持在网页里填写，建议在 CLI 里处理。')}</div>
      ${p.mode === 'url' && p.url ? `<div class="reason"><a href="${esc(p.url)}" target="_blank" rel="noopener noreferrer">${esc(p.url)}</a></div>` : ''}
      <div class="approval-actions">
        <button type="button" class="btn danger" data-elicit="decline">拒绝</button>
        <button type="button" class="btn ghost" data-elicit="cancel">取消</button>
      </div>
    </div>`;
  }

  return `<div class="approval" data-rid="${esc(r.id)}" role="alertdialog" aria-label="未知请求" tabindex="-1">
    ${head(`不支持的请求：${r.method}`)}
    <pre class="tool-body">${esc(JSON.stringify(p, null, 2).slice(0, 2000))}</pre>
    <div class="reason">Codex 仍在等待回应。可以拒绝它，或到 CLI 里处理。</div>
    <div class="approval-actions">
      <button type="button" class="btn danger" data-decision="reject-unknown">拒绝</button>
    </div>
  </div>`;
}

async function respondEntry(entry, payload) {
  try {
    await respond(entry.id, payload);
    state.pending.delete(entry.id);
    paintApprovals();
  } catch (err) {
    toast(err.message || '回应失败');
  }
}

// Esc 快捷拒绝：只处理命令/文件/旧版审批；其它需要表单的请求留给用户自己填
function declineTopApproval() {
  const ok = (m) => (m.startsWith('item/') && m.endsWith('requestApproval')) || m === 'execCommandApproval' || m === 'applyPatchApproval';
  const entry = [...state.pending.values()].sort(approvalSort).find((x) => ok(x.method));
  if (!entry) return false;
  respondEntry(entry, decisionPayload(entry.method, 'decline', entry.params || {}));
  toast('已拒绝 1 条审批（Esc）');
  return true;
}

function decisionPayload(method, kind, p) {
  const legacy = method === 'execCommandApproval' || method === 'applyPatchApproval';
  if (kind === 'amend') {
    const arr = p.proposedExecpolicyAmendment || [];
    return legacy
      ? { decision: { approved_execpolicy_amendment: { proposed_execpolicy_amendment: arr } } }
      : { decision: { acceptWithExecpolicyAmendment: { execpolicy_amendment: arr } } };
  }
  if (legacy) {
    if (kind === 'accept') return { decision: 'approved' };
    if (kind === 'session') return { decision: 'approved_for_session' };
    if (kind === 'decline') return { decision: { denied: { rejection: '' } } };
    return { decision: 'abort' };
  }
  const map = { accept: 'accept', session: 'acceptForSession', decline: 'decline', cancel: 'cancel' };
  return { decision: map[kind] || 'decline' };
}

async function handleApprovalClick(e) {
  const card = e.target.closest('.approval');
  if (!card) return;
  const rid = card.dataset.rid;
  const entry = state.pending.get(rid);
  if (!entry) return;
  const p = entry.params || {};

  const decision = e.target.closest('[data-decision]')?.dataset.decision;
  if (decision) {
    e.target.disabled = true;
    if (decision === 'reject-unknown') {
      return respondEntry(entry, { error: { code: -32000, message: 'Declined by user in CDX' } });
    }
    return respondEntry(entry, decisionPayload(entry.method, decision, p));
  }

  const perm = e.target.closest('[data-perm]')?.dataset.perm;
  if (perm) {
    e.target.disabled = true;
    const result = perm === 'deny'
      ? { permissions: {}, scope: 'turn' }
      : { permissions: p.permissions || {}, scope: perm };
    return respondEntry(entry, result);
  }

  const elicit = e.target.closest('[data-elicit]')?.dataset.elicit;
  if (elicit) {
    e.target.disabled = true;
    return respondEntry(entry, { action: elicit, content: null, _meta: null });
  }

  const act = e.target.closest('[data-act]')?.dataset.act;
  if (act === 'submit-input') {
    const answers = {};
    let missing = false;
    for (const q of p.questions || []) {
      const chosen = card.querySelector(`input[name="q_${cssEsc(entry.id)}_${cssEsc(q.id)}"]:checked`);
      const other = card.querySelector(`[data-other="${cssEsc(q.id)}"]`);
      const vals = [];
      if (chosen) vals.push(chosen.value);
      if (other && other.value.trim()) vals.push(other.value.trim());
      if (!vals.length && q.options && q.options.length) missing = true;
      answers[q.id] = { answers: vals };
    }
    if (missing) {
      toast('请为每个问题选择一个选项');
      return;
    }
    return respondEntry(entry, { answers });
  }
  if (act === 'skip-input') {
    return respondEntry(entry, { answers: {} });
  }
}

/* ------------------------------------------------------------------ scroll / header */

function isOpen(id, dflt) {
  return openState.has(id) ? openState.get(id) : dflt;
}

function paintHeader() {
  if (paintSuspended()) { state.uiDirty = true; return; }
  const titleEl = $('#thread-title');
  titleEl.textContent = state.title || '新对话';
  titleEl.title = state.threadId || '';
  updateTitle();
  paintBranch();
  syncTopbarHeight();
}

function updateFavicon() {
  const link = document.querySelector('link[rel="icon"]');
  if (!link) return;
  const href = state.doneUnread.size ? withBase('/favicon-attention.svg') : withBase('/favicon.svg');
  if (link.getAttribute('href') !== href) link.setAttribute('href', href);
}

function markDoneUnread(tid) {
  if (!tid) return;
  state.doneUnread.add(tid);
  updateTitle();
}

function clearDoneUnread(tid) {
  if (!tid || !state.doneUnread.delete(tid)) return;
  updateTitle();
}

function completionPreview(tid, turn) {
  let items = Array.isArray(turn?.items) ? turn.items : [];
  if (!items.length && tid === state.threadId) items = [...state.items.values()];
  const answer = finalAnswer(items);
  return String(answer || '').replace(/\s+/g, ' ').trim().slice(0, 120);
}

function maybeNotifyCompletion(tid, turn) {
  if (!document.hidden || !tid || !notifyEnabled()) return;
  if (typeof Notification !== 'function' || Notification.permission !== 'granted') return;
  const body = completionPreview(tid, turn) || '回合已完成';
  try {
    const n = new Notification(threadLabelById(tid) || 'CDX', { body, tag: tid });
    n.onclick = () => {
      window.focus();
      if (tid && tid !== state.threadId) resumeThread(tid, { silent: true }).catch(() => {});
      else clearDoneUnread(tid);
      try { n.close(); } catch { /* ignore */ }
    };
  } catch { /* 通知被浏览器策略阻止时保持静默 */ }
}

function notifyEnabled() {
  return LS.get('notify-done', false) === true;
}

function updateTitle() {
  const name = state.threadId ? (state.title || '会话') : '新对话';
  const unread = state.doneUnread.size;
  const pending = unread ? `●${unread > 1 ? unread : ''} ` : (state.pending.size > 0 ? '● ' : '');
  document.title = `${pending}${state.running ? '… ' : ''}${name} · CDX`;
  updateFavicon();
}

const SEND_ICON = '<svg class="send-icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M8.3125 0.980183C8.66767 1.0531 8.97902 1.20418 9.2627 1.43233C9.48724 1.61297 9.73029 1.85793 9.97949 2.10714L14.707 6.83468L13.293 8.24874L9 3.95577V15.0417H7V3.95577L2.70703 8.24874L1.29297 6.83468L6.02051 2.10714C6.26971 1.85793 6.51277 1.61297 6.7373 1.43233C6.97662 1.23986 7.28445 1.04402 7.6875 0.980183C7.8973 0.947006 8.1031 0.95516 8.3125 0.980183Z" fill="currentColor"></path></svg>';
const STOP_ICON = '<svg class="stop-icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><rect x="4" y="4" width="8" height="8" rx="2" fill="currentColor"></rect></svg>';
// 插队图标：与命令折叠/工作区树同款的 chevron 造型，用 SVG 而非字符。
const STEER_ICON = '<svg class="steer-icon" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true"><path d="M8 4.1 13.2 9.3 11.8 10.7 8 6.9 4.2 10.7 2.8 9.3Z" fill="currentColor"></path></svg>';

function composerHasInput() {
  const el = $('#input');
  return !!((el && el.value.trim()) || state.images.length);
}

let sendBtnIcon = '';
function refreshSendButton() {
  const send = $('#btn-send');
  if (!send) return;
  const hasInput = composerHasInput();
  const stopping = state.running && !hasInput;
  send.disabled = !state.running && !hasInput;
  const icon = stopping ? 'stop' : 'send';
  if (icon !== sendBtnIcon) {
    sendBtnIcon = icon;
    send.innerHTML = stopping ? STOP_ICON : SEND_ICON;
    send.classList.toggle('is-stop', stopping);
  }
  // 运行中但已输入 → 发送/排队；运行中且为空 → 停止；空闲 → 发送。
  send.title = stopping ? '停止本轮' : (state.running ? '发送并排队（Enter）' : '发送（Enter）');
  send.setAttribute('aria-label', stopping ? '停止' : '发送');
}

function updateSendEnabled() { refreshSendButton(); }

function updateStatus() {
  if (paintSuspended()) { state.uiDirty = true; return; }
  refreshSendButton();
  updateTitle();
}

function scrollToBottom(force = false) {
  const box = $('#messages');
  if (!box) return;
  let dist = null;
  if (force || state.nearBottom) {
    // 直接赋 scrollTop，配合下面的已知距离，避免读完 scrollHeight 后又读一遍。
    box.scrollTop = box.scrollHeight;
    state.nearBottom = true;
    dist = 0;
  }
  updateLatest(dist);
}

let lastScrollAt = 0;
let scrollTrail = null;
function scheduleScroll() {
  if (paintSuspended()) return;
  // 同步节流：不能依赖 rAF，后台标签页里它会被暂停，流式输出就永远不跟底。
  const now = Date.now();
  if (now - lastScrollAt >= 40) {
    lastScrollAt = now;
    scrollToBottom();
  }
  // markdown/字体/代码块会在最后一次增量之后继续撑高，补一次收尾滚动。
  if (scrollTrail) clearTimeout(scrollTrail);
  scrollTrail = setTimeout(() => {
    scrollTrail = null;
    if (state.nearBottom) scrollToBottom(true);
  }, 160);
}

function updateLatest(dist = null) {
  const box = $('#messages');
  const btn = $('#btn-latest');
  if (!box || !btn) return;
  if (dist == null) dist = box.scrollHeight - box.scrollTop - box.clientHeight;
  const trimmed = !!state.historyTailTrimmed;
  btn.hidden = !trimmed && (dist < 160 || state.order.length === 0);
  btn.classList.toggle('latest-trimmed', trimmed);
  if (trimmed) {
    btn.textContent = '回到最新';
    btn.title = '较新的历史已释放，点击回到最新';
  } else {
    btn.textContent = '↓';
    btn.title = '';
  }
}

/* ---------------------------------------------------------------- turn rail */

/* 一轮一条横线：悬停显示这一轮的提问/回答预览，点击跳到该轮。 */
let railSig = '';
let railActive = -1;
let railGroupsCache = null;
let railRaf = 0;
let railActiveRaf = 0;
let railTops = { sig: '', tops: [] };

function invalidateRailPositions() {
  railTops = { sig: '', tops: [] };
}

function invalidateRailModel() {
  railGroupsCache = null;
}

function turnGroups() {
  if (railGroupsCache) return railGroupsCache;
  const groups = [];
  for (const id of state.order) {
    const it = state.items.get(id);
    if (!it) continue;
    if (it.type === 'userMessage') {
      const text = (it.content || []).filter((c) => c.type === 'text').map((c) => c.text).join('\n');
      groups.push({ itemId: id, title: text.replace(/\s+/g, ' ').trim(), answer: '' });
    } else if (it.type === 'agentMessage' && groups.length) {
      const g = groups[groups.length - 1];
      if (!g.answer) g.answer = (it.text || '').replace(/\s+/g, ' ').trim();
    }
  }
  railGroupsCache = groups;
  return groups;
}

function railNode(id) {
  return messageNode(id);
}

function railArtifactText(names) {
  if (!names.length) return '';
  const shown = names.slice(0, 6).join('、');
  return names.length > 6 ? `${shown} 等 ${names.length} 个文件` : shown;
}

/** 步骤条跟随内容区视图：会话看轮次，产物看实际渲染的产物分组，预览没有刻度。 */
function railModel() {
  if (convoView.mode === 'artifacts') {
    return {
      kind: 'artifacts',
      scroller: $('#artifact-view'),
      groups: artifactRailGroups.map((g) => ({
        id: g.turnId,
        heading: g.label,
        title: '',
        text: railArtifactText(g.names),
      })),
      node: (id) => $(`#artifact-view .ap-group[data-turn-id="${cssEsc(id)}"]`),
    };
  }
  if (convoView.mode === 'file') {
    return { kind: 'file', scroller: null, groups: [], node: () => null };
  }
  return {
    kind: 'chat',
    scroller: $('#messages'),
    groups: turnGroups().map((g, i) => ({
      id: g.itemId,
      heading: `第 ${i + 1} 轮`,
      title: g.title || '（无文字消息）',
      text: g.answer.slice(0, 240),
    })),
    node: railNode,
  };
}

function scheduleRailRender() {
  if (railRaf) return;
  railRaf = requestAnimationFrame(() => {
    railRaf = 0;
    renderTurnRail();
  });
}

function renderTurnRail() {
  const track = $('#rail-track');
  if (!track) return;
  const model = railModel();
  const groups = model.groups;
  if (groups.length < 2) {
    track.innerHTML = '';
    railSig = '';
    railActive = -1;
    invalidateRailPositions();
    hideRailPreview();
    return;
  }
  const sig = model.kind + ':' + groups.map((g) => g.id).join('|');
  if (sig !== railSig) {
    railSig = sig;
    railActive = -1;
    invalidateRailPositions();
    hideRailPreview();
    track.innerHTML = groups.map((g, i) => {
      const label = model.kind === 'artifacts'
        ? `跳到${g.heading}的产物`
        : `跳到第 ${i + 1} 轮：${(g.title || '空消息').slice(0, 60)}`;
      return `<button type="button" class="rail-mark" data-i="${i}" aria-label="${esc(label)}" aria-current="false"></button>`;
    }).join('');
  }
  updateRailActive();
}

function scheduleRailActive() {
  if (railActiveRaf) return;
  railActiveRaf = requestAnimationFrame(() => {
    railActiveRaf = 0;
    updateRailActive();
  });
}

function updateRailActive() {
  const track = $('#rail-track');
  const model = railModel();
  const box = model.scroller;
  if (!track || !box || !track.children.length) return;
  // 窄屏 / 移动端轮次条是 display:none，滚动时不必逐帧量所有轮次的位置。
  if (!track.clientWidth) return;
  const groups = model.groups;
  const st = box.scrollTop;
  const sig = model.kind + ':' + groups.map((g) => g.id).join('|');
  if (railTops.sig !== sig) {
    const base = box.getBoundingClientRect().top - st;
    railTops = {
      sig,
      tops: groups.map((g) => {
        const el = model.node(g.id);
        return el ? el.getBoundingClientRect().top - base : 0;
      }),
    };
  }
  let active = 0;
  const probe = st + 140;
  for (let i = 0; i < railTops.tops.length; i++) {
    if (railTops.tops[i] <= probe) active = i;
    else break;
  }
  if (model.kind === 'chat' && state.nearBottom) active = groups.length - 1;
  if (active === railActive) return;
  railActive = active;
  for (let i = 0; i < track.children.length; i++) {
    track.children[i].classList.toggle('active', i === active);
    track.children[i].setAttribute('aria-current', i === active ? 'true' : 'false');
  }
}

function hideRailPreview() {
  const p = $('#rail-preview');
  if (p) { p.hidden = true; p.innerHTML = ''; }
}

function showRailPreview(index, mark) {
  const p = $('#rail-preview');
  const rail = $('#turn-rail');
  const g = railModel().groups[index];
  if (!p || !rail || !g || !mark) return;
  p.innerHTML = `<div class="rp-turn">${esc(g.heading)}</div>` +
    (g.title ? `<div class="rp-title">${esc(g.title)}</div>` : '') +
    (g.text ? `<div class="rp-text">${esc(g.text)}</div>` : '');
  p.hidden = false;
  const rr = rail.getBoundingClientRect();
  const mr = mark.getBoundingClientRect();
  const center = mr.top - rr.top + mr.height / 2;
  p.style.top = '0px';
  requestAnimationFrame(() => {
    if (p.hidden) return;
    const ph = p.offsetHeight || 90;
    p.style.top = `${Math.max(6, Math.min(center - ph / 2, rr.height - ph - 6))}px`;
  });
}

let jumpSeq = 0;
function jumpToTurn(index) {
  const model = railModel();
  const g = model.groups[index];
  const box = model.scroller;
  if (!g || !box) return;
  const el = model.node(g.id);
  if (!el) return;
  const seq = ++jumpSeq;
  const targetTop = () => el.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop - 16;
  const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  box.scrollTo({ top: targetTop(), behavior: reduce ? 'auto' : 'smooth' });
  hideRailPreview();
  if (model.kind !== 'chat') return;
  state.nearBottom = false;
  // 条目用了 content-visibility：滚动前，视口外历史按估算高度占位，
  // 进入视口后才换成真实高度，落点会偏几百像素，且要布局稳定几次。
  // 滚动落定后连续回测对齐，偏差归零即停。
  let n = 0;
  const align = () => {
    if (seq !== jumpSeq || state.nearBottom) return;
    const want = targetTop();
    if (Math.abs(want - box.scrollTop) > 2) box.scrollTop = want;
    if (++n < 4) setTimeout(align, 120);
  };
  let started = false;
  const settle = () => {
    if (started) return;
    started = true;
    box.removeEventListener('scrollend', settle);
    if (seq !== jumpSeq) return;
    align();
  };
  box.addEventListener('scrollend', settle, { once: true });
  setTimeout(settle, reduce ? 100 : 900);
}

function initTurnRail() {
  const track = $('#rail-track');
  const box = $('#messages');
  const artBox = $('#artifact-view');
  if (!track || !box) return;
  track.addEventListener('pointerover', (e) => {
    const m = e.target.closest('.rail-mark');
    if (m) showRailPreview(Number(m.dataset.i), m);
  });
  track.addEventListener('pointerleave', hideRailPreview);
  track.addEventListener('scroll', hideRailPreview, { passive: true });
  track.addEventListener('focusin', (e) => {
    const m = e.target.closest('.rail-mark');
    if (m) showRailPreview(Number(m.dataset.i), m);
  });
  track.addEventListener('focusout', () => {
    setTimeout(() => { if (!track.contains(document.activeElement)) hideRailPreview(); }, 60);
  });
  track.addEventListener('click', (e) => {
    const m = e.target.closest('.rail-mark');
    if (m) jumpToTurn(Number(m.dataset.i));
  });
  box.addEventListener('scroll', scheduleRailActive, { passive: true });
  if (artBox) artBox.addEventListener('scroll', scheduleRailActive, { passive: true });
  window.addEventListener('resize', () => { invalidateRailPositions(); scheduleRailRender(); });
  if ('ResizeObserver' in window) {
    const ro = new ResizeObserver(() => scheduleRailRender());
    ro.observe(box);
    if (artBox) ro.observe(artBox);
  }
}

function renderBanner() {
  const el = $('#banner');
  if (!el) return;
  const msgs = [];
  if (state.fatal) { el.hidden = true; return; }
  if (!state.connected && state.ready) msgs.push(['warn', '与服务端的连接已断开，正在重连…']);
  const missing = (state.workspaces || []).filter((w) => w.exists === false);
  if (missing.length) msgs.push(['warn', `${missing.length} 个工作区目录不存在：${missing.map((w) => baseName(w.path)).join('、')}`]);
  const b = state.boot || {};
  if (b.requiresOpenaiAuth && !b.account && !b.keyPresent) {
    msgs.push(['danger', '还没有登录：请在终端运行 codex login，或 export CODEX_API_KEY 后重启。']);
  }
  if (!msgs.length) { el.hidden = true; el.innerHTML = ''; return; }
  el.hidden = false;
  el.className = 'banner ' + msgs[0][0];
  el.innerHTML = msgs.map(([tone, text]) => `<div class="banner-line ${tone}">${esc(text)}</div>`).join('');
}

function showSidebar(open) {
  $('#sidebar').classList.toggle('open', open);
  $('#backdrop').hidden = !open || !isMobile();
  $('#btn-menu').setAttribute('aria-expanded', String(open));
}

/* ------------------------------------------------------------------ drafts / attachments / queue */

let suppressDraft = false;

function loadDraft() {
  const input = $('#input');
  if (!input) return;
  suppressDraft = true;
  input.value = LS.get('draft:' + threadKey(), '');
  suppressDraft = false;
  autosize();
}

const saveDraft = debounce(() => {
  if (suppressDraft) return;
  const v = $('#input').value;
  if (v) LS.set('draft:' + threadKey(), v);
  else LS.del('draft:' + threadKey());
}, 250);

// Chrome 123+ 支持 CSS field-sizing: content，输入框高度由浏览器自己维护；
// 这时 JS 每敲一个字都写 height 再读 scrollHeight，会强制整页同步布局，
// 长会话（上千条消息）下单次就上百毫秒，表现为“键已按下、字迟迟不出现”。
const nativeAutosize = (() => {
  try { return CSS.supports('field-sizing', 'content'); } catch { return false; }
})();

let autosizeRaf = 0;
function autosize() {
  if (nativeAutosize) return;
  // 旧浏览器兜底：同一帧内多次调用合并成一次布局，而不是每次按键都量一遍。
  if (autosizeRaf) return;
  autosizeRaf = requestAnimationFrame(() => {
    autosizeRaf = 0;
    const t = $('#input');
    if (!t) return;
    t.style.height = 'auto';
    t.style.height = Math.min(t.scrollHeight, 200) + 'px';
  });
}

function paintAttachments() {
  const box = $('#attachments');
  if (!box) return;
  if (!state.images.length) {
    box.hidden = true;
    box.innerHTML = '';
    updateSendEnabled();
    return;
  }
  box.hidden = false;
  box.innerHTML = state.images.map((img, i) => `<div class="img-chip" title="${esc(img.name || '')}">
    <img src="${esc(withBase(img.url))}" alt="" />
    <span>${esc(img.name || '图片')}</span>
    <button type="button" class="mini" data-remove-img="${i}" aria-label="移除图片">✕</button>
  </div>`).join('');
  updateSendEnabled();
}

function paintQueue() {
  const box = $('#queue');
  if (!box) return;
  if (!state.queue.length) {
    box.hidden = true;
    box.innerHTML = '';
    return;
  }
  box.hidden = false;
  // 只有当前确实有运行中的回合时才允许插队（turn/steer 需要 expectedTurnId）。
  const canSteer = !!(state.running && state.turnId);
  box.innerHTML = state.queue.map((q, i) => `<div class="queue-item">
    <span class="pill">排队 ${i + 1}</span>
    <span class="q-text">${esc(q.text || `[${q.images.length} 张图片]`)}</span>
    <button type="button" class="mini" data-remove-queue="${i}" aria-label="移除排队消息">✕</button>
    ${canSteer ? `<button type="button" class="mini steer-btn" data-steer-queue="${i}" title="插队到当前回合" aria-label="插队到当前回合">${STEER_ICON}</button>` : ''}
  </div>`).join('');
}

async function addFiles(files) {
  const list = [...files].filter((f) => /^image\/(png|jpeg|gif|webp)$/.test(f.type));
  if (!list.length) return;
  if (state.images.length + list.length > 6) {
    toast('最多一次附 6 张图片');
  }
  let dupNotified = false;
  for (const f of list.slice(0, Math.max(0, 6 - state.images.length))) {
    if (f.size > 10 * 1024 * 1024) { toast(`${f.name || '图片'} 超过 10MB，已跳过`); continue; }
    try {
      const res = await fetch(withBase('/api/upload'), {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': f.type, 'X-Codex-Web': '1' },
        body: f,
      });
      if (res.status === 401) { showFatal('访问令牌已失效，请用新网址重新打开。'); return; }
      const j = await res.json();
      if (!j.ok) { toast(j.error?.message || '上传失败'); continue; }
      // 服务端按内容哈希落盘：同一张图重复粘贴会拿到相同路径，只保留第一张。
      if (state.images.some((img) => img.path === j.path)) {
        if (!dupNotified) { toast('相同图片已在附件中'); dupNotified = true; }
        continue;
      }
      state.images.push({ path: j.path, url: j.url, name: (f.name || '粘贴的图片').slice(0, 40) });
      paintAttachments();
    } catch (err) {
      toast('上传失败：' + err.message);
    }
  }
}

/* ------------------------------------------------------------------ send */

function normalizeCwd(p) {
  if (!p) return undefined;
  if (p === '~') return state.boot?.home || undefined;
  if (p.startsWith('~/')) return (state.boot?.home || '') + p.slice(1);
  return p;
}

function sandboxPolicy(value) {
  return sandboxPolicyFor(value || state.ddPerm.value);
}

function buildInput(text, images, skills) {
  const input = [];
  if (text) input.push({ type: 'text', text, text_elements: [] });
  for (const skill of skills || []) {
    if (skill?.name && skill?.path) input.push({ type: 'skill', name: skill.name, path: skill.path });
  }
  for (const img of images || []) {
    if (img.path) input.push({ type: 'localImage', path: img.path });
  }
  return input;
}

const SLASH_COMMANDS = new Set(['/new', '/stop', '/compact', '/model', '/status', '/export', '/help']);

async function handleSlash(text) {
  const parts = text.trim().split(/\s+/);
  const cmd = parts[0];
  if (!SLASH_COMMANDS.has(cmd)) return false;
  const arg = parts.slice(1).join(' ');
  if (cmd === '/new') { newThread(); return true; }
  if (cmd === '/stop') { await stop(); return true; }
  if (cmd === '/compact') {
    if (!state.threadId) { toast('还没有会话可以压缩'); return true; }
    if (!(await confirmCompactCost())) return true;
    const j = await api('/api/threads/compact', { threadId: state.threadId });
    toast(j.ok ? '正在压缩上下文…' : (j.error?.message || '压缩失败'));
    return true;
  }
  if (cmd === '/model') {
    if (!arg) {
      toast(`当前模型：${state.ddModel.label || '(跟随 config)'}`);
      return true;
    }
    const seen = new Set();
    const hits = CdxModelPair.matches(arg, modelCatalog()).filter((m) => {
      const k = CdxModelPair.key(m);
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    });
    if (!hits.length) { toast(`没找到模型：${arg}`); return true; }
    if (hits.length > 1) {
      const list = hits.map((m) => `${providerDisplayName(m.provider || '', m.source || '')} · ${m.label || m.value}`).join('、');
      toast(`命中多个模型：${list}。用 /model <provider> <名称> 指定；选择未改变`);
      return true;
    }
    const m = hits[0];
    const choice = { source: m.source || '', provider: m.provider || '', model: m.value ?? m.model };
    setModelChoice(choice);
    state.modelExplicit = true;
    buildEffortOptions();
    warnCacheBreak('已换模型：缓存前缀会全部失效，下一轮输入按全价计费；任务切换建议新开会话。');
    toast(`下一条消息使用 ${providerDisplayName(choice.provider, choice.source)} · ${m.label || m.value}`);
    return true;
  }
  if (cmd === '/status') {
    const model = state.ddModel.label || '(跟随 config)';
    const u = state.usage;
    const tokens = u ? `累计 ${u.total?.totalTokens ?? 0} tokens` : '暂无用量数据';
    addSystemNote(`${model} · ${state.running ? '运行中' : '空闲'} · ${tokens}`);
    return true;
  }
  if (cmd === '/export') {
    if (!state.threadId) { toast('还没有会话可以导出'); return true; }
    exportThread(state.threadId).catch((e) => toast(e.message));
    return true;
  }
  if (cmd === '/help') {
    addSystemNote('可用命令：/new 新对话 · /stop 停止 · /compact 压缩上下文 · /model [名称] 切换模型 · /status 状态 · /export 导出 Markdown · / 或 $ 触发技能');
    return true;
  }
  return true;
}

async function send() {
  if (switchConfirmActive) {
    toast('正在确认切换 provider，请先完成确认');
    return;
  }
  if (convoView.mode !== 'chat') setConvoView('chat');
  closeFilePop(); closeSkillPop();
  const inputEl = $('#input');
  let text = inputEl.value.trim();
  const images = state.images.slice();
  if (!text && !images.length) return;
  if (text.startsWith('/') && await handleSlash(text)) {
    inputEl.value = '';
    autosize();
    LS.del('draft:' + threadKey());
    return;
  }

  let skills = [];
  if (state.cwd && /(^|[\s\p{P}])[$/][A-Za-z0-9_-]+/u.test(text)) {
    const available = await loadSkills(state.cwd);
    const resolved = resolveSkillMentions(text, available);
    text = resolved.text;
    skills = resolved.skills;
  }

  if (otherTabBusy(state.threadId)) {
    toast('另一个标签页正在这个会话里运行，等它结束后再发。');
    return;
  }

  if (state.running) {
    state.queue.push({ text, images, skills });
    inputEl.value = '';
    state.images = [];
    autosize();
    paintAttachments();
    updateSendEnabled();
    paintQueue();
    LS.del('draft:' + threadKey());
    toast('已加入队列，本轮结束后自动发送');
    return;
  }

  inputEl.value = '';
  state.images = [];
  autosize();
  paintAttachments();
  updateSendEnabled();
  LS.del('draft:' + threadKey());
  await startTurn({ text, images, skills });
}

/* 发送前的唯一决定：新线程带 provider 创建；同来源同 provider 直接下一轮；
   已有线程的显式来源或 provider 变化先恢复（有历史时先确认）。 */
function sendDecision() {
  const choice = CdxModelPair.pairOf(state.modelChoice) || { source: '', provider: '', model: '' };
  const { source, provider, model } = choice;
  const selection = provider && model ? { source, provider, model } : undefined;
  const threadId = state.threadId;
  if (!threadId) return { kind: 'start', threadId, source, provider, model, selection };
  if (provider && state.modelExplicit
      && (source !== (state.threadSource || '') || provider !== (state.threadProvider || ''))) {
    const hasHistory = (state.historyTurns || []).length > 0 || state.items.size > 0;
    return { kind: 'resume', threadId, source, provider, model, selection, confirm: hasHistory };
  }
  return { kind: 'turn', threadId, source, provider, model, selection };
}

// 切换确认弹窗打开期间的全局闩：挡住并发发送/新对话/切换会话，避免确认窗口里
// 线程或选择被改掉后仍按旧决定发送。
let switchConfirmActive = false;

/* 取消切换时把草稿放回输入框，不吞掉用户已输入的内容。 */
function restoreDraft(msg) {
  const input = $('#input');
  if (msg.text && input && !input.value) {
    input.value = msg.text;
    autosize();
    LS.set('draft:' + threadKey(), msg.text);
  }
  if (msg.images?.length) {
    state.images = msg.images.concat(state.images).slice(0, 6);
    paintAttachments();
  }
  updateSendEnabled();
}

async function startTurn(msg) {
  if (switchConfirmActive) {
    restoreDraft(msg);
    return;
  }
  const decision = sendDecision();
  if (decision.kind === 'resume' && decision.confirm) {
    switchConfirmActive = true;
    let ok = false;
    try {
      ok = await appConfirm({
        title: '切换 provider',
        text: `当前会话上下文将发送给 ${providerDisplayName(decision.provider, decision.source)}，不能只发送新消息。`,
        okText: '确认切换',
      });
    } finally {
      switchConfirmActive = false;
    }
    // 确认期间线程或选择若已变化，旧决定作废：不发任何 RPC，草稿回填。
    const unchanged = state.threadId === decision.threadId
      && CdxModelPair.same(state.modelChoice, {
        source: decision.source, provider: decision.provider, model: decision.model,
      });
    if (!ok || !unchanged) {
      restoreDraft(msg);
      return;
    }
  }
  state.running = true;
  state.turnStartedAt = Date.now();
  scheduleActivityLayout();
  beginTurnUsage();
  // 首条消息发出后工作区就定下来了，立刻把下拉换成只读项。
  paintBranch();
  // 发送即视为“跟随最新”，即使用户之前往上翻过也回到会话底部。
  state.nearBottom = true;
  scrollToBottom(true);
  // Tell other tabs this thread is in use so they do not send a competing turn.
  broadcast({ type: 'busy', threadId: state.threadId });
  updateStatus();
  const perm = permissionPreset(state.ddPerm.value);
  const settings = {
    model: state.modelChoice?.model || undefined,
    modelProvider: decision.provider || undefined,
    approvalPolicy: perm.approval,
    sandbox: perm.sandbox,
    sandboxPolicy: sandboxPolicy(perm.value),
    effort: state.ddEffort.value || undefined,
    cwd: normalizeCwd(state.cwd),
  };
  try {
    if (!state.threadId) {
      const res = await rpc('thread/start', {
        cwd: settings.cwd,
        model: settings.model,
        modelProvider: settings.modelProvider,
        approvalPolicy: settings.approvalPolicy,
        sandbox: settings.sandbox,
      }, undefined, decision.selection ? { modelSelection: decision.selection } : {});
      const thread = res.thread || {};
      state.threadId = thread.id || null;
      if (!state.threadId) throw new Error('thread/start 没有返回会话 ID');
      // 新线程完成时记录 thread/start 的 provider/source，之后的同来源同 provider 发送不再恢复。
      state.threadProvider = (typeof res.modelProvider === 'string' && res.modelProvider) || settings.modelProvider || '';
      state.threadSource = state.threadProvider === (decision.provider || '') ? (decision.source || '') : '';
      loadArtifactTurns(state.threadId);
      state.title = thread.name || titleFromQuestion(msg.text) || '新对话';
      const now = Date.now();
      upsertThread({
        ...thread,
        id: state.threadId,
        name: thread.name || state.title,
        preview: thread.preview || msg.text.slice(0, 80),
        cwd: thread.cwd || settings.cwd || state.cwd,
        createdAt: thread.createdAt || now,
        updatedAt: thread.updatedAt || now,
      });
      const meta = metaOf(state.threadId);
      meta.running = true;
      meta.awaiting = false;
      const groupPath = thread.cwd || settings.cwd || state.cwd;
      if (groupPath) {
        state.expanded[groupPath] = true;
        LS.set('ws-expanded', state.expanded);
      }
      LS.set('threadId', state.threadId);
      if (groupPath) LS.set('last:' + groupPath, state.threadId);
      paintHeader();
      schedulePaintWorkspaces();
      api('/api/threads/rename', { threadId: state.threadId, name: state.title }).catch(() => {});
    } else if (decision.kind === 'resume') {
      // 显式切换：resume body 只含 threadId/model/modelProvider；内核核对目标 provider
      // 已返回，这里再核对一次，失败绝不发 turn，也不动用户选择。
      const res = await rpc('thread/resume', {
        threadId: decision.threadId,
        model: decision.model,
        modelProvider: decision.provider,
      }, undefined, decision.selection ? { modelSelection: decision.selection } : {});
      if ((res?.modelProvider || '') !== decision.provider) {
        throw new Error(`thread/resume 未确认 provider ${decision.provider}，本轮不发送`);
      }
      state.threadProvider = decision.provider;
      state.threadSource = decision.source || '';
    }
    const turnParams = {
      threadId: state.threadId,
      input: buildInput(msg.text, msg.images, msg.skills),
      cwd: settings.cwd,
      model: settings.model,
      approvalPolicy: settings.approvalPolicy,
      sandboxPolicy: settings.sandboxPolicy,
      effort: settings.effort,
    };
    const baseline = await readGitSnapshot(settings.cwd || state.cwd);
    pendingArtifactBaseline = baseline && state.threadId
      ? { threadId: state.threadId, baseline }
      : null;
    // thread not found 的重试由内核按顶层 modelSelection 恢复并核对 provider。
    const turnRes = await rpc('turn/start', turnParams, undefined,
      decision.selection ? { modelSelection: decision.selection } : {});
    state.turnId = turnRes?.turn?.id || state.turnId;
    hideErrorBanner('send');
    loadThreads({ reset: true }).catch(() => {});
  } catch (err) {
    pendingArtifactBaseline = null;
    state.running = false;
    state.turnStartedAt = 0;
    scheduleActivityLayout();
    paintBranch();
    if (state.threadId) {
      const meta = metaOf(state.threadId);
      meta.running = false;
      meta.awaiting = false;
    }
    if (state.turnUsage?.active) finishTurnUsage();
    updateStatus();
    restoreDraft(msg);
    reportOperationError(err, () => {
      if (msg.text && $('#input').value === msg.text) {
        $('#input').value = '';
        autosize();
        LS.del('draft:' + threadKey());
      }
      if (msg.images?.length) state.images = state.images.filter((img) => !msg.images.includes(img));
      paintAttachments();
      return startTurn(msg);
    }, 'send', '发送失败');
  }
}

function maybeSendQueued() {
  if (state.running || switchConfirmActive) return;
  if (!state.queue.length) return;
  const next = state.queue.shift();
  paintQueue();
  setTimeout(() => startTurn(next), 150);
}

async function stop() {
  if (!state.threadId || !state.turnId) {
    toast('当前没有可停止的回合');
    return;
  }
  try {
    await rpc('turn/interrupt', { threadId: state.threadId, turnId: state.turnId });
    if (state.queue.length) {
      state.queue = [];
      paintQueue();
      toast('已停止，排队的消息也一并清空');
    }
    setTimeout(() => syncActiveThread().catch(() => {}), 1200);
  } catch (err) {
    toast(err.message);
  }
}

// 把某条排队消息插队到当前回合：直接 turn/steer 给正在运行的回合，
// 让它在本轮内立刻看到这条追加输入，成功后从队列移除。
async function steerQueueItem(i) {
  const q = state.queue[i];
  if (!q) return;
  if (!state.threadId || !state.turnId) {
    toast('当前没有运行中的回合，无法插队');
    return;
  }
  const btn = document.querySelector(`[data-steer-queue="${i}"]`);
  if (btn) btn.disabled = true;
  try {
    await rpc('turn/steer', {
      threadId: state.threadId,
      expectedTurnId: state.turnId,
      input: buildInput(q.text, q.images, q.skills),
    });
    const idx = state.queue.indexOf(q);
    if (idx >= 0) state.queue.splice(idx, 1);
    paintQueue();
    toast('已插队到当前回合');
  } catch (err) {
    if (btn) btn.disabled = false;
    toast(err.message || '插队失败');
  }
}

/* ------------------------------------------------------- @文件补全 */

const filePop = { open: false, items: [], index: 0, timer: 0, seq: 0, ac: null };

function fileToken() {
  const input = $('#input');
  if (!input || document.activeElement !== input) return null;
  const pos = input.selectionStart ?? 0;
  const m = input.value.slice(0, pos).match(/(^|[\s(])@([^\s@]*)$/);
  if (!m) return null;
  return { start: pos - m[2].length - 1, query: m[2], end: pos };
}

function closeFilePop() {
  filePop.open = false; filePop.items = []; filePop.index = 0;
  if (filePop.ac) { filePop.ac.abort(); filePop.ac = null; }
  const box = $('#file-pop');
  if (box) { box.hidden = true; box.innerHTML = ''; }
}

function renderFilePop(files) {
  const box = $('#file-pop');
  if (!box) return;
  if (!files.length) return closeFilePop();
  filePop.items = files; filePop.index = 0;
  box.innerHTML = files.map((f, i) => {
    const slash = f.lastIndexOf('/');
    const dir = slash > 0 ? f.slice(0, slash + 1) : '';
    const name = slash > 0 ? f.slice(slash + 1) : f;
    return `<button type="button" class="file-pop-item${i === 0 ? ' on' : ''}" data-file="${esc(f)}" role="option"><span class="fp-dir">${esc(dir)}</span><span class="fp-name">${esc(name)}</span></button>`;
  }).join('');
  box.hidden = false;
  filePop.open = true;
}

function paintFilePopActive() {
  const box = $('#file-pop');
  if (!box) return;
  box.querySelectorAll('.file-pop-item').forEach((el, i) => el.classList.toggle('on', i === filePop.index));
  box.querySelector('.file-pop-item.on')?.scrollIntoView({ block: 'nearest' });
}

function updateFilePop() {
  const ctx = fileToken();
  if (!ctx) return closeFilePop();
  closeSkillPop();
  clearTimeout(filePop.timer);
  if (filePop.ac) { filePop.ac.abort(); filePop.ac = null; }
  const seq = ++filePop.seq;
  filePop.timer = setTimeout(async () => {
    if (filePop.ac) { filePop.ac.abort(); filePop.ac = null; }
    const ac = new AbortController();
    filePop.ac = ac;
    try {
      const r = await fetch(withBase(`/api/files?cwd=${encodeURIComponent(state.cwd || '')}&q=${encodeURIComponent(ctx.query)}`), { credentials: 'same-origin', signal: ac.signal });
      if (seq !== filePop.seq) return;
      if (filePop.ac === ac) filePop.ac = null;
      const j = await r.json();
      if (!j.ok) return closeFilePop();
      renderFilePop(j.files || []);
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      if (filePop.ac === ac) filePop.ac = null;
      if (seq === filePop.seq) closeFilePop();
    }
  }, 120);
}

function acceptFile(pathRel) {
  const ctx = fileToken();
  const input = $('#input');
  if (!ctx || !input) return closeFilePop();
  const insert = '@' + pathRel + ' ';
  input.value = input.value.slice(0, ctx.start) + insert + input.value.slice(ctx.end);
  const caret = ctx.start + insert.length;
  input.setSelectionRange(caret, caret);
  closeFilePop();
  autosize(); saveDraft(); input.focus();
}

function filePopKey(e) {
  if (!filePop.open) return false;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const n = filePop.items.length;
    if (n) { filePop.index = (filePop.index + (e.key === 'ArrowDown' ? 1 : -1) + n) % n; paintFilePopActive(); }
    return true;
  }
  if (e.key === 'Enter' || e.key === 'Tab') {
    if (!filePop.items.length) return false;
    e.preventDefault();
    acceptFile(filePop.items[filePop.index]);
    return true;
  }
  if (e.key === 'Escape') { e.preventDefault(); closeFilePop(); return true; }
  return false;
}


/* ------------------------------------------------- / 技能与命令 */

const BUILTIN_COMMANDS = [
  { insert: '/new ', label: '/new', desc: '开始新对话', kind: '命令' },
  { insert: '/stop ', label: '/stop', desc: '停止当前回合', kind: '命令' },
  { insert: '/compact ', label: '/compact', desc: '压缩上下文', kind: '命令' },
  { insert: '/model ', label: '/model', desc: '查看或切换模型（可跟名称）', kind: '命令' },
  { insert: '/status ', label: '/status', desc: '查看当前状态', kind: '命令' },
  { insert: '/export ', label: '/export', desc: '导出为 Markdown', kind: '命令' },
  { insert: '/help ', label: '/help', desc: '查看内置命令', kind: '命令' },
];

const skillPop = { open: false, items: [], index: 0, query: null, skills: [], cwd: '', loadedAt: 0, loading: '' };
let skillLoad = null;

function skillToken() {
  const input = $('#input');
  if (!input || document.activeElement !== input) return null;
  const pos = input.selectionStart ?? 0;
  const m = input.value.slice(0, pos).match(/(^|[\s\p{P}])([\/$])([^\s\/$]*)$/u);
  if (!m) return null;
  // URL（https:/）和 Windows 路径（C:\）里的斜杠不弹技能提示。
  if (/[:/\\$]/.test(m[1])) return null;
  const start = pos - m[3].length - 1;
  return {
    start,
    query: m[3],
    end: pos,
    trigger: m[2],
    atStart: input.value.slice(0, start).trim() === '',
  };
}

function closeSkillPop() {
  skillPop.open = false; skillPop.items = []; skillPop.index = 0; skillPop.query = null;
  const box = $('#skill-pop');
  if (box) { box.hidden = true; box.innerHTML = ''; }
}

function loadSkills(cwd, force = false) {
  if (!cwd) return Promise.resolve([]);
  if (!force && skillPop.cwd === cwd) return Promise.resolve(skillPop.skills);
  if (skillLoad) return skillLoad;
  skillPop.loading = cwd;
  skillLoad = fetch(withBase(`/api/skills?cwd=${encodeURIComponent(cwd)}`), { credentials: 'same-origin' })
    .then((r) => r.json())
    .then((j) => {
      if (j.ok) {
        skillPop.skills = j.skills || [];
        skillPop.cwd = j.cwd || cwd;
        skillPop.loadedAt = Date.now();
      }
      return skillPop.cwd === cwd ? skillPop.skills : [];
    })
    .catch(() => (skillPop.cwd === cwd ? skillPop.skills : []))
    .finally(() => {
      skillPop.loading = '';
      skillLoad = null;
      if (skillPop.open) updateSkillPop();
    });
  return skillLoad;
}

function ensureSkills(cwd) {
  if (!cwd) return Promise.resolve([]);
  if (skillPop.cwd === cwd && Date.now() - skillPop.loadedAt < 60000) return Promise.resolve(skillPop.skills);
  return loadSkills(cwd, true);
}

// 把句中/开头的 /skill 与 $skill 统一成 Codex 的 $skill，并返回需要显式附带的 skill 输入项。
function resolveSkillMentions(text, skills) {
  const byName = new Map((skills || []).map((s) => [s.name, s]));
  const found = [];
  if (!byName.size) return { text, skills: found };
  const re = /(^|[\s\p{P}])([$/])([A-Za-z0-9_/-]+)/gu;
  const normalized = String(text).replace(re, (match, pre, sigil, name) => {
    if (sigil === '/' && /[:/\\]/.test(pre)) return match;
    if (name.includes('/')) return match;
    const skill = byName.get(name);
    if (!skill) return match;
    if (!found.includes(skill)) found.push(skill);
    return sigil === '/' ? pre + '$' + name : match;
  });
  return { text: normalized, skills: found };
}

function skillItems(query, ctx = {}) {
  const q = (query || '').toLowerCase();
  // 内置斜杠命令只在消息开头有意义；句中只提示技能。
  const cmd = (ctx.trigger === '/' && ctx.atStart) ? BUILTIN_COMMANDS
    .filter((c) => !q || c.label.slice(1).toLowerCase().includes(q) || c.desc.includes(q))
    .map((c) => ({ ...c })) : [];
  const sigil = ctx.trigger === '/' ? '/' : '$';
  const skills = skillPop.skills
    .filter((s) => !q || s.name.toLowerCase().includes(q) ||
      (s.shortDescription || s.description || '').toLowerCase().includes(q))
    .map((s) => ({
      insert: sigil + s.name + ' ',
      label: sigil + s.name,
      desc: s.shortDescription || s.description || s.path || '',
      kind: '技能',
      name: s.name,
      path: s.path,
    }));
  return cmd.concat(skills);
}

function paintSkillPopActive() {
  const box = $('#skill-pop');
  if (!box) return;
  box.querySelectorAll('.skill-pop-item').forEach((el, i) => el.classList.toggle('on', i === skillPop.index));
  box.querySelector('.skill-pop-item.on')?.scrollIntoView({ block: 'nearest' });
}

function renderSkillPop() {
  const box = $('#skill-pop');
  if (!box) return;
  const ctx = skillToken();
  if (!ctx) return closeSkillPop();
  if (skillPop.query !== ctx.query) { skillPop.query = ctx.query; skillPop.index = 0; }
  const items = skillItems(ctx.query, ctx).slice(0, 18);
  skillPop.items = items;
  if (!items.length) {
    // 句中输入 /usr、$HOME 这类普通路径时不打扰，直接收起。
    if (!skillPop.loading && !ctx.atStart) return closeSkillPop();
    const msg = skillPop.loading ? '正在加载技能…'
      : (ctx.trigger === '/' && ctx.atStart ? '没有匹配的技能或命令' : '没有匹配的技能');
    box.innerHTML = `<div class="skill-pop-empty">${msg}</div>`;
  } else {
    box.innerHTML = items.map((it, i) => `
      <button type="button" class="skill-pop-item${i === skillPop.index ? ' on' : ''}" data-skill-i="${i}" role="option">
        <span class="sp-main"><span class="sp-name">${esc(it.label)}</span><span class="sp-desc">${esc(it.desc)}</span></span>
        <span class="sp-kind${it.kind === '技能' ? ' skill' : ''}">${it.kind}</span>
      </button>`).join('');
  }
  box.hidden = false;
  skillPop.open = true;
}

function updateSkillPop() {
  const ctx = skillToken();
  if (!ctx) return closeSkillPop();
  closeFilePop();
  if (state.cwd && (skillPop.cwd !== state.cwd || Date.now() - skillPop.loadedAt > 60000)) ensureSkills(state.cwd);
  renderSkillPop();
}

function acceptSkill(i) {
  const item = skillPop.items[i];
  const ctx = skillToken();
  const input = $('#input');
  if (!item || !ctx || !input) return closeSkillPop();
  const insert = item.insert;
  input.value = input.value.slice(0, ctx.start) + insert + input.value.slice(ctx.end);
  const caret = ctx.start + insert.length;
  input.setSelectionRange(caret, caret);
  closeSkillPop();
  autosize(); saveDraft(); input.focus();
}

function skillPopKey(e) {
  if (!skillPop.open) return false;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const n = skillPop.items.length;
    if (n) { skillPop.index = (skillPop.index + (e.key === 'ArrowDown' ? 1 : -1) + n) % n; paintSkillPopActive(); }
    return true;
  }
  if (e.key === 'Enter' || e.key === 'Tab') {
    if (!skillPop.items.length) return false;
    e.preventDefault();
    acceptSkill(skillPop.index);
    return true;
  }
  if (e.key === 'Escape') { e.preventDefault(); closeSkillPop(); return true; }
  return false;
}

/* ------------------------------------------------------------------ quote */

let quoteTimer = 0;
let quoteText = '';
let composerSel = { start: 0, end: 0 };

function noteComposerSelection() {
  const input = $('#input');
  if (!input) return;
  composerSel = { start: input.selectionStart ?? 0, end: input.selectionEnd ?? 0 };
}

function hideQuotePop() {
  const pop = $('#quote-pop');
  if (pop) pop.hidden = true;
  quoteText = '';
}

function scheduleQuoteCheck() {
  clearTimeout(quoteTimer);
  quoteTimer = setTimeout(checkQuoteSelection, 40);
}

function checkQuoteSelection() {
  const pop = $('#quote-pop');
  const root = $('#messages');
  if (!pop || !root) return;
  const sel = document.getSelection();
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) { hideQuotePop(); return; }
  const range = sel.getRangeAt(0);
  if (!root.contains(range.commonAncestorContainer)) { hideQuotePop(); return; }

  const startEl = range.startContainer.nodeType === 3 ? range.startContainer.parentElement : range.startContainer;
  const endEl = range.endContainer.nodeType === 3 ? range.endContainer.parentElement : range.endContainer;
  if (startEl?.closest('button, .msg-role, .msg-actions, .card-head, .diff-head, .out-fold > summary') ||
      endEl?.closest('button, .msg-role, .msg-actions, .card-head, .diff-head, .out-fold > summary')) {
    hideQuotePop();
    return;
  }

  const text = range.toString();
  if (!text.trim()) { hideQuotePop(); return; }
  const rect = range.getBoundingClientRect();
  if (!rect || (!rect.width && !rect.height)) { hideQuotePop(); return; }
  if (rect.bottom < 0 || rect.top > window.innerHeight) { hideQuotePop(); return; }

  quoteText = text;
  pop.hidden = false;
  const half = (pop.offsetWidth || 56) / 2;
  const below = rect.top < 58;
  let x = Math.max(half + 8, Math.min(window.innerWidth - half - 8, rect.left + rect.width / 2));
  const y = below ? Math.min(window.innerHeight - 8, rect.bottom + 8) : Math.max(8, rect.top - 8);
  // 选中消息第一行时，气泡默认会压住上方的「YOU / AI」标签，向右让开。
  const role = startEl?.closest('.item')?.querySelector('.msg-role');
  if (role) {
    const labelRange = document.createRange();
    labelRange.selectNodeContents(role.firstChild || role);
    const rr = labelRange.getBoundingClientRect();
    const popTop = rect.top - 36;
    const popBottom = rect.top - 8;
    if (popTop < rr.bottom && popBottom > rr.top) x = Math.max(x, rr.right + half + 8);
  }
  x = Math.max(half + 8, Math.min(window.innerWidth - half - 8, x));
  pop.classList.toggle('below', below);
  pop.style.left = `${x}px`;
  pop.style.top = `${y}px`;
}

function applyQuote(selectedText = quoteText) {
  const source = typeof selectedText === 'string' ? selectedText : quoteText;
  const text = source.trim();
  if (!text) return;
  const input = $('#input');
  const start = composerSel.start;
  const end = composerSel.end;
  const safeStart = Math.min(start, input.value.length);
  const safeEnd = Math.min(Math.max(end, safeStart), input.value.length);
  const before = input.value.slice(0, safeStart);
  const after = input.value.slice(safeEnd);
  const block = text.replace(/\r/g, '').split('\n')
    .map((line) => (line.trim() ? `> ${line.replace(/\s+$/, '')}` : '>'))
    .join('\n');
  const lead = before && !before.endsWith('\n') ? '\n' : '';
  const insert = `${lead}${block}\n\n`;
  input.value = before + insert + after;
  const pos = (before + insert).length;
  composerSel = { start: pos, end: pos };
  hideQuotePop();
  input.focus();
  input.setSelectionRange(pos, pos);
  noteComposerSelection();
  input.scrollTop = input.scrollHeight;
  autosize();
  saveDraft();
  updateSendEnabled();
  updateSkillPop();
  updateFilePop();
}

function selectionPointInRange(range, x, y) {
  const pos = document.caretRangeFromPoint?.(x, y) || document.caretPositionFromPoint?.(x, y);
  if (!pos) return true;
  const node = pos.startContainer || pos.offsetNode;
  const offset = pos.startOffset ?? pos.offset ?? 0;
  if (!node) return true;
  try { return range.isPointInRange(node, offset); } catch { return false; }
}

function conversationSelectionAt(e) {
  const selection = document.getSelection();
  const root = $('#messages');
  if (!selection || selection.rangeCount !== 1 || selection.isCollapsed || !root) return null;
  const range = selection.getRangeAt(0);
  if ((e.clientX || e.clientY) && !selectionPointInRange(range, e.clientX, e.clientY)) return null;
  const snapshot = selectionSnapshot(range, root);
  return snapshot ? { snapshot, range: range.cloneRange() } : null;
}

function restoreConversationSelection(selected, text) {
  const selection = document.getSelection();
  if (!selection || !selected.range) return;
  const current = selection.toString();
  if (current && current !== text) return;
  selection.removeAllRanges();
  selection.addRange(selected.range);
}

async function copyConversationSelection(selected, text) {
  const copied = await copyText(text);
  if (!copied) {
    toast('复制失败，请允许剪贴板访问后重试', 4200);
    return;
  }
  restoreConversationSelection(selected, text);
}

function compareCodeMirrorPositions(a, b) {
  return (a.line - b.line) || (a.ch - b.ch);
}

function codeMirrorPointInSelection(editor, selection, x, y) {
  if (!editor?.coordsChar || (!x && !y)) return true;
  const point = editor.coordsChar({ left: x, top: y }, 'window');
  const a = selection.anchor;
  const b = selection.head;
  const from = compareCodeMirrorPositions(a, b) <= 0 ? a : b;
  const to = compareCodeMirrorPositions(a, b) <= 0 ? b : a;
  return compareCodeMirrorPositions(point, from) >= 0 && compareCodeMirrorPositions(point, to) <= 0;
}

function textOffsetWithin(root, node, offset) {
  const range = document.createRange();
  range.selectNodeContents(root);
  range.setEnd(node, offset);
  return range.toString().length;
}

function sourceSelectionAt(e) {
  const tab = activeConvoTab();
  const body = $('#fp-view-body');
  if (!tab || tab.kind !== 'view' || !body) return null;
  if (body.classList.contains('has-cm')) {
    const editor = currentCodeEditor();
    if (!editor?.somethingSelected?.()) return null;
    const wrapper = editor.getWrapperElement?.();
    if (wrapper && !wrapper.contains(e.target)) return null;
    const selection = editor.listSelections?.()[0];
    const snapshot = codeMirrorSelection(editor);
    if (!selection || !snapshot || !codeMirrorPointInSelection(editor, selection, e.clientX, e.clientY)) return null;
    return { snapshot, tab, editor, anchor: selection.anchor, head: selection.head };
  }
  if (!body.classList.contains('has-src')) return null;
  const pre = body.querySelector('.fp-file-src');
  const selection = document.getSelection();
  if (!pre || !selection || selection.rangeCount !== 1 || selection.isCollapsed) return null;
  const range = selection.getRangeAt(0);
  if (!pre.contains(range.commonAncestorContainer)) return null;
  if ((e.clientX || e.clientY) && !selectionPointInRange(range, e.clientX, e.clientY)) return null;
  const text = range.toString();
  if (!text) return null;
  const start = textOffsetWithin(pre, range.startContainer, range.startOffset);
  const end = textOffsetWithin(pre, range.endContainer, range.endOffset);
  const lines = lineRangeAtOffsets(tab._text || '', start, end);
  return {
    snapshot: { text, ...lines },
    tab,
    range: range.cloneRange(),
  };
}

function restoreSourceSelection(selected, text) {
  if (selected.editor) {
    if (selected.editor.getSelection() && selected.editor.getSelection() !== text) return;
    selected.editor.setSelection(selected.anchor, selected.head);
    return;
  }
  restoreConversationSelection(selected, text);
}

async function copySourceSelection(selected) {
  const copied = await copyText(selected.snapshot.text);
  if (!copied) {
    toast('复制失败，请允许剪贴板访问后重试', 4200);
    return;
  }
  restoreSourceSelection(selected, selected.snapshot.text);
}

function insertSourceReference(reference) {
  if (!reference) return;
  const input = $('#input');
  if (!input) return;
  const inserted = insertReferenceIntoDraft(
    input.value,
    input.selectionStart ?? input.value.length,
    input.selectionEnd ?? input.value.length,
    reference,
  );
  input.value = inserted.value;
  const pos = inserted.caret;
  input.focus();
  input.setSelectionRange(pos, pos);
  input.dispatchEvent(new Event('input', { bubbles: true }));
  autosize();
}

function sourceMenuItems(selected) {
  const items = [{ label: '复制', action: () => copySourceSelection(selected) }];
  const reference = formatSourceReference(
    selected.tab.path,
    state.cwd,
    selected.snapshot.startLine,
    selected.snapshot.endLine,
  );
  if (reference) {
    items.push({ label: '添加到对话', action: () => insertSourceReference(reference) });
  }
  return items;
}

/* ------------------------------------------------------------------ wiring */

const lightboxView = {
  scale: 1,
  x: 0,
  y: 0,
  pointers: new Map(),   // pointerId -> { x, y }（client 坐标）
  pinch: null,           // 双指手势起点：{ scale, dist }
  lastMid: null,         // 上一帧两指中点
  lastClient: null,      // 单指平移的上一个点
  downAt: null,          // 手指落点，用于判定「轻点」
  moved: 0,              // 本次手势最大位移，>6px 不算轻点
  draggedAt: 0,          // 最近一次手势结束时间
};

function paintLightbox() {
  const box = $('#lightbox');
  const img = box?.querySelector('img');
  if (!box || !img) return;
  img.style.transform = `translate(${lightboxView.x}px, ${lightboxView.y}px) scale(${lightboxView.scale})`;
  box.classList.toggle('zoomed', lightboxView.scale > 1.001);
  box.dataset.zoom = `${Math.round(lightboxView.scale * 100)}%`;
  img.style.cursor = lightboxView.scale <= 1.001
    ? 'zoom-out'
    : (lightboxView.pointers.size ? 'grabbing' : 'grab');
}

/** client 坐标 → 相对预览区中心的坐标（与 zoom.js 的 anchor 约定一致）。 */
function lightboxAnchor(clientX, clientY) {
  const r = $('#lightbox')?.getBoundingClientRect();
  if (!r) return { x: 0, y: 0 };
  return { x: clientX - (r.left + r.width / 2), y: clientY - (r.top + r.height / 2) };
}

function lightboxBounds(view = lightboxView) {
  const box = $('#lightbox');
  const img = box?.querySelector('img');
  if (!box || !img) return { maxX: 0, maxY: 0 };
  return panBounds({
    width: img.offsetWidth,
    height: img.offsetHeight,
    scale: view.scale,
    viewW: box.clientWidth,
    viewH: box.clientHeight,
  });
}

/** 写入视图并夹住平移；所有缩放/拖动都走这里。 */
function applyLightboxView(next) {
  const v = clampPan(next, lightboxBounds(next));
  lightboxView.scale = v.scale;
  lightboxView.x = v.x;
  lightboxView.y = v.y;
  paintLightbox();
}

function resetLightbox() {
  lightboxView.scale = 1;
  lightboxView.x = 0;
  lightboxView.y = 0;
  lightboxView.pointers.clear();
  lightboxView.pinch = null;
  lightboxView.lastMid = null;
  lightboxView.lastClient = null;
  lightboxView.downAt = null;
  lightboxView.moved = 0;
  paintLightbox();
}

function openLightbox(src) {
  const box = $('#lightbox');
  const img = box?.querySelector('img');
  if (!box || !img) return;
  img.src = src;
  img.addEventListener('load', () => { if (!box.hidden) paintLightbox(); }, { once: true });
  resetLightbox();
  box.hidden = false;
}

function closeLightbox() {
  const box = $('#lightbox');
  if (!box) return;
  box.hidden = true;
  resetLightbox();
}

/** tab 条的事件绑定：切换视图、开关菜单、键盘、外部关闭、Alt+T。 */
function bindAgentTabs() {
  const box = $('#agent-tabs');
  if (!box) return;
  box.addEventListener('click', (e) => {
    const close = e.target.closest('[data-close]');
    if (close) {
      e.stopPropagation();
      closeConvoTab(close.dataset.close);
      return;
    }
    const act = e.target.closest('[data-act]')?.dataset.act;
    if (act === 'tab-file') {
      e.stopPropagation();
      activateConvoTab(e.target.closest('[data-act]').dataset.id);
      return;
    }
    if (act === 'tab-artifacts') {
      e.stopPropagation();
      setConvoView('artifacts');
      return;
    }
    if (act !== 'tab-main') return;
    e.stopPropagation();
    // 不在会话视图（正在看产物）时，一次点击只负责切回来
    if (convoView.mode !== 'chat' || agentViewer.open) { setConvoView('chat'); return; }
    // 没有子智能体时菜单里只有「会话」一项，弹出来没有意义
    if (!taskMembers().length) return;
    // 鼠标点开不抢焦点；键盘触发（Enter / Space）的 detail 为 0，把焦点放进菜单
    if (menuOpen()) closeTaskMenu(); else openTaskMenu({ focus: e.detail === 0 });
  });
  // 文件标签中键关闭；右键复用统一的文件操作菜单（不激活、不关闭）。
  box.addEventListener('auxclick', (e) => {
    if (e.button !== 1) return;
    const tab = e.target.closest('.agent-tab-file');
    if (!tab) return;
    e.preventDefault();
    closeConvoTab(tab.dataset.id);
  });
  box.addEventListener('contextmenu', (e) => {
    const el = e.target.closest('.agent-tab-file');
    if (!el) return;
    const path = fileTabPath(convoTabById(el.dataset.id), state.cwd);
    if (!path) return;
    e.preventDefault();
    openCtxMenuAtEvent(e, el, fileMenuItems(path, { terminal: true }));
  });
  box.addEventListener('keydown', (e) => {
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      const el = e.target.closest('.agent-tab-file');
      const path = fileTabPath(convoTabById(el?.dataset.id), state.cwd);
      if (!path) return;
      e.preventDefault();
      openCtxMenuAtEvent(e, el, fileMenuItems(path, { terminal: true }));
      return;
    }
    if (e.key !== 'ArrowDown') return;
    if (!e.target.closest('[data-act="tab-main"]')) return;
    e.preventDefault();
    openTaskMenu();
  });
  // 外部关闭：pointerdown 捕获阶段判断，此时点击目标还没被任何重绘摘出文档。
  document.addEventListener('pointerdown', (e) => {
    if (!menuOpen()) return;
    const el = taskMenuEl;
    const path = typeof e.composedPath === 'function' ? e.composedPath() : [];
    if (el && (path.includes(el) || el.contains(e.target))) return;
    if (path.includes(box) || box.contains(e.target)) return;
    closeTaskMenu({ focus: false });
  }, true);
  // Esc 先关菜单；用捕获阶段抢在「关回放」之前。
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !menuOpen()) return;
    e.preventDefault();
    e.stopPropagation();
    closeTaskMenu();
  }, true);
  window.addEventListener('resize', () => {
    syncTopbarHeight();
    if (menuOpen()) positionTaskMenu();
  });
  document.addEventListener('keydown', (e) => {
    if (!e.altKey || (e.key !== 't' && e.key !== 'T')) return;
    if (e.target.closest?.('input, textarea, [contenteditable="true"]')) return;
    if (!$('#agent-tabs .agent-tab') || !taskMembers().length) return;
    e.preventDefault();
    if (menuOpen()) closeTaskMenu(); else openTaskMenu();
  });
}

/* 侧栏「视图选项」菜单：显示方式 / 排序 / 归档筛选 / 刷新。 */
function initViewMenu() {
  const btn = $('#btn-view');
  const menu = $('#ws-menu');
  if (!btn || !menu) return;
  const items = () => [...menu.querySelectorAll('.ws-menu-item')];
  const paintTrigger = () => btn.classList.toggle('active', !!state.archivedView);
  let limitPanel = false;
  const renderMenu = () => {
    menu.innerHTML = menuHtml({
      sort: state.sort,
      archived: state.archivedView,
      view: state.viewMode,
      sessionLimit: state.sessionLimit,
      sessionLimitPanel: limitPanel,
    });
  };
  const close = ({ focus = false } = {}) => {
    if (menu.hidden) return;
    limitPanel = false;
    menu.hidden = true;
    btn.classList.remove('open');
    btn.setAttribute('aria-expanded', 'false');
    if (focus) btn.focus();
  };
  const open = () => {
    limitPanel = false;
    renderMenu();
    menu.hidden = false;
    btn.classList.add('open');
    btn.setAttribute('aria-expanded', 'true');
    const cur = menu.querySelector('[aria-checked="true"]') || items()[0];
    cur?.focus();
  };

  paintTrigger();
  btn.addEventListener('click', (e) => {
    e.stopPropagation();
    if (menu.hidden) open(); else close();
  });
  btn.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      if (menu.hidden) open();
      items()[0]?.focus();
    }
  });
  menu.addEventListener('click', (e) => {
    e.stopPropagation();
    const item = e.target.closest('.ws-menu-item');
    if (!item) return;
    const act = item.dataset.act;
    if (act === 'session-limit-open') {
      if (!state.sessionLimit.enabled) {
        state.sessionLimit = normalizeWorkspaceSessionLimit({ ...state.sessionLimit, enabled: true });
        LS.set('ws-session-limit', state.sessionLimit);
        schedulePaintWorkspaces();
      }
      limitPanel = true;
      renderMenu();
      menu.scrollTop = 0;
      menu.querySelector('[aria-checked="true"]')?.focus();
      return;
    }
    if (act === 'session-limit-count') {
      state.sessionLimit = normalizeWorkspaceSessionLimit({
        ...state.sessionLimit,
        count: Number(item.dataset.value),
      });
      LS.set('ws-session-limit', state.sessionLimit);
      close({ focus: true });
      schedulePaintWorkspaces();
      return;
    }
    if (act === 'session-limit-disable') {
      state.sessionLimit = normalizeWorkspaceSessionLimit({ ...state.sessionLimit, enabled: false });
      LS.set('ws-session-limit', state.sessionLimit);
      close({ focus: true });
      schedulePaintWorkspaces();
      return;
    }
    if (act === 'view') {
      const v = item.dataset.value;
      state.viewMode = v === 'workspace' || v === 'attention' ? v : 'tree';
      LS.set('ws-view', state.viewMode);
      close({ focus: true });
      schedulePaintWorkspaces();
      return;
    }
    if (act === 'sort') {
      state.sort = item.dataset.value === 'name' ? 'name' : 'updated';
      LS.set('sort', state.sort);
      close({ focus: true });
      schedulePaintWorkspaces();
      return;
    }
    if (act === 'filter') {
      state.archivedView = item.dataset.value === 'only';
      paintTrigger();
      close({ focus: true });
      loadThreads({ reset: true });
      return;
    }
    close({ focus: true });
    if (act === 'refresh') loadThreads({ reset: true });
  });
  menu.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      close({ focus: true });
      return;
    }
    if (e.key === 'Tab') { close(); return; }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
    e.preventDefault();
    const list = items();
    if (!list.length) return;
    const at = list.indexOf(document.activeElement);
    let next = e.key === 'Home' ? 0 : e.key === 'End' ? list.length - 1 : at + (e.key === 'ArrowDown' ? 1 : -1);
    next = Math.max(0, Math.min(list.length - 1, next));
    list[next].focus();
  });
  document.addEventListener('click', (e) => {
    if (menu.hidden) return;
    if (menu.contains(e.target) || btn.contains(e.target)) return;
    close();
  });
}

function wireUI() {
  const input = $('#input');
  const quotePop = $('#quote-pop');
  quotePop.addEventListener('mousedown', (e) => e.preventDefault());
  quotePop.addEventListener('click', () => applyQuote());
  $('#ctx-menu')?.addEventListener('mousedown', (e) => e.preventDefault());
  $('#fp-view-body')?.addEventListener('contextmenu', (e) => {
    const selected = sourceSelectionAt(e);
    if (!selected) return;
    e.preventDefault();
    hideQuotePop();
    openCtxMenuAtEvent(e, e.target, sourceMenuItems(selected));
  }, true);
  document.addEventListener('selectionchange', scheduleQuoteCheck);
  buildSettingsSelects();

  $('#btn-settings')?.addEventListener('click', () => openSettings('general'));
  $('#tab-general')?.addEventListener('click', () => switchSettingsTab('general'));
  $('#tab-cost')?.addEventListener('click', () => switchSettingsTab('cost'));
  $('#settings-close')?.addEventListener('click', closeSettings);
  $('#settings-done')?.addEventListener('click', closeSettings);
  $('#settings')?.addEventListener('click', (e) => { if (e.target === $('#settings')) closeSettings(); });
  $('#settings')?.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') { e.stopPropagation(); closeSettings(); }
  });
  $('#settings-activity')?.addEventListener('change', (e) => {
    LS.set('collapse-activity', !!e.target.checked);
    activitySig = '';
    repaintActivityCards();
    layoutActivity();
  });
  $('#settings-gitignore')?.addEventListener('change', (e) => {
    const box = e.target;
    saveGitIgnoreFilter(box.checked).catch((err) => {
      box.checked = gitIgnoreFilterOn();
      toast(err.message || '保存设置失败');
    });
  });
  $('#settings-changes')?.addEventListener('change', (e) => {
    const box = e.target;
    saveChangesTab(box.checked).catch((err) => {
      box.checked = changesTabEnabled();
      toast(err.message || '保存设置失败');
    });
  });
  $('#settings-short-title')?.addEventListener('change', (e) => {
    const box = e.target;
    saveKeepTitleOnShortCommand(box.checked).catch((err) => {
      box.checked = keepTitleOnShortCommandEnabled();
      toast(err.message || '保存设置失败');
    });
  });
  $('#settings-notify')?.addEventListener('change', async (e) => {
    const box = e.target;
    if (!box.checked) { LS.set('notify-done', false); return; }
    if (typeof Notification !== 'function') {
      box.checked = false;
      LS.set('notify-done', false);
      toast('当前浏览器不支持桌面通知');
      return;
    }
    let permission = Notification.permission;
    if (permission === 'default') {
      try { permission = await Notification.requestPermission(); } catch { permission = 'denied'; }
    }
    if (permission !== 'granted') {
      box.checked = false;
      LS.set('notify-done', false);
      toast('浏览器未授予通知权限');
      return;
    }
    LS.set('notify-done', true);
  });
  // 另一个标签页改了设置，这边同步。
  window.addEventListener('storage', (e) => {
    if (e.key === 'codex-web:collapse-activity') {
      syncSettingsUi();
      activitySig = '';
      repaintActivityCards();
      layoutActivity();
    } else if (e.key === 'codex-web:notify-done') {
      syncSettingsUi();
    }
  });
  $('#cost-refresh')?.addEventListener('click', () => {
    loadCostPanel().catch((err) => toast(err.message || '读取失败'));
  });
  $('#cost-apply')?.addEventListener('click', () => {
    applyCostConfig().catch((err) => toast(err.message || '写入失败'));
  });
  $('#cost-body')?.addEventListener('change', (e) => {
    if (e.target.matches('input[data-cost-key]')) updateCostApplyButton();
  });
  $('#cost-guard')?.addEventListener('change', (e) => LS.set('cost-guard', !!e.target.checked));

  // 错误条：主操作失败时的持久提示；轻量反馈仍走 toast。
  $('#error-banner-close')?.addEventListener('click', () => hideErrorBanner());
  $('#error-banner-retry')?.addEventListener('click', retryErrorBanner);

  // 会话内搜索。
  const msgSearch = $('#msg-search');
  const msgSearchInput = $('#msg-search-input');
  msgSearchInput?.addEventListener('input', (e) => scheduleMsgSearch(e.target.value));
  $('#msg-search-close')?.addEventListener('click', () => closeMsgSearch());
  $('#msg-search-results')?.addEventListener('click', (e) => {
    const row = e.target.closest('[data-msg-search-index]');
    if (!row) return;
    jumpToSearchMatch(msgSearchState.results[Number(row.dataset.msgSearchIndex)]);
  });
  msgSearch?.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault(); e.stopPropagation(); closeMsgSearch();
      return;
    }
    if (!msgSearchState.results.length) return;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault(); e.stopPropagation();
      const n = msgSearchState.results.length;
      const step = e.key === 'ArrowDown' ? 1 : -1;
      msgSearchState.active = (msgSearchState.active + step + n) % n;
      paintMsgSearchResults();
      return;
    }
    if (e.key === 'Enter' && e.target === msgSearchInput) {
      const hit = msgSearchState.results[msgSearchState.active];
      if (!hit) return;
      e.preventDefault(); e.stopPropagation();
      jumpToSearchMatch(hit);
    }
  });

  // 快速切换会话浮层。
  const quickSwitch = $('#quick-switch');
  const quickSwitchInput = $('#quick-switch-input');
  quickSwitchInput?.addEventListener('input', (e) => {
    quickSwitchState.items = quickSwitchCandidates(e.target.value);
    quickSwitchState.active = quickSwitchState.items.length ? 0 : -1;
    paintQuickSwitch();
  });
  $('#quick-switch-list')?.addEventListener('click', (e) => {
    const row = e.target.closest('[data-quick-id]');
    if (row) chooseQuickSwitch(row.dataset.quickId);
  });
  quickSwitch?.addEventListener('click', (e) => {
    if (e.target === quickSwitch) closeQuickSwitch();
  });
  quickSwitch?.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault(); e.stopPropagation(); closeQuickSwitch();
      return;
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault(); e.stopPropagation();
      if (!quickSwitchState.items.length) return;
      const n = quickSwitchState.items.length;
      const step = e.key === 'ArrowDown' ? 1 : -1;
      quickSwitchState.active = (quickSwitchState.active + step + n) % n;
      paintQuickSwitch();
      return;
    }
    if (e.key === 'Enter' && e.target === quickSwitchInput) {
      e.preventDefault(); e.stopPropagation();
      chooseQuickSwitch();
    }
  });

  $('#messages').addEventListener('scroll', hideQuotePop, { passive: true });
  window.addEventListener('resize', hideQuotePop);
  window.addEventListener('blur', hideQuotePop);
  document.addEventListener('mousedown', (e) => {
    if (!e.target.closest('#quote-pop')) hideQuotePop();
  }, true);
  input.addEventListener('input', () => { autosize(); noteComposerSelection(); saveDraft(); updateSkillPop(); updateFilePop(); updateSendEnabled(); });
  input.addEventListener('contextmenu', (e) => {
    e.preventDefault();
    const snapshot = composerSelection(input);
    openCtxMenuAtEvent(e, input, composerMenuItems(input, snapshot));
  });
  input.addEventListener('keyup', noteComposerSelection);
  input.addEventListener('click', noteComposerSelection);
  input.addEventListener('select', noteComposerSelection);
  input.addEventListener('focus', noteComposerSelection);
  input.addEventListener('blur', noteComposerSelection);
  input.addEventListener('keydown', (e) => {
    if (skillPopKey(e)) return;
    if (filePopKey(e)) return;
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      send();
    }
  });
  input.addEventListener('blur', () => setTimeout(() => { closeFilePop(); closeSkillPop(); }, 150));
  $('#file-pop').addEventListener('click', (e) => {
    const row = e.target.closest('[data-file]');
    if (row) acceptFile(row.dataset.file);
  });
  $('#skill-pop').addEventListener('click', (e) => {
    const row = e.target.closest('[data-skill-i]');
    if (row) acceptSkill(Number(row.dataset.skillI));
  });
  input.addEventListener('paste', (e) => {
    const files = e.clipboardData?.files;
    if (files && files.length) {
      e.preventDefault();
      addFiles(files);
    }
  });

  $('#btn-files')?.addEventListener('click', () => { toggleFilePanel().catch(() => {}); });
  $('#fp-close')?.addEventListener('click', () => setFilePanel(false));
  $('#fp-refresh')?.addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    if (btn.classList.contains('spinning')) return;
    btn.classList.add('spinning');
    const started = Date.now();
    try {
      await refreshActiveFpTab();
    } catch (err) {
      toast(err.message || '刷新失败');
    } finally {
      // 本地很快返回时也保证图标转够 0.5s，给出可见反馈。
      const left = 500 - (Date.now() - started);
      if (left > 0) await new Promise((r) => setTimeout(r, left));
      btn.classList.remove('spinning');
    }
  });
  $('#fp-view-mode')?.addEventListener('click', () => {
    const tab = activeConvoTab();
    if (!tab || tab.kind !== 'view' || tab._text == null) return;
    if (tab._line) { tab._line = null; tab.raw = false; }
    else tab.raw = !tab.raw;
    renderFileViewBody(tab, tab._text);
  });
  const copyCwd = () => {
    const p = fp.root || state.cwd;
    if (!p) return;
    copyText(p).then(() => toast('已复制工作区路径：' + p)).catch(() => toast('复制失败', 4000));
  };
  const head = $('#fp-head');
  head?.addEventListener('click', copyCwd);
  head?.addEventListener('contextmenu', (e) => {
    const root = workspaceRoot();
    if (!root) return;
    e.preventDefault();
    openCtxMenuAtEvent(e, head, dirMenuItems(root));
  });
  head?.addEventListener('keydown', (e) => {
    if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
      const root = workspaceRoot();
      if (!root) return;
      e.preventDefault();
      openCtxMenuAtEvent(e, head, dirMenuItems(root));
      return;
    }
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    copyCwd();
  });
  $('#btn-collapse')?.addEventListener('click', () => setSidebarCollapsed(true));
  $('#capsule')?.addEventListener('click', () => setSidebarCollapsed(false));
  $('#btn-theme')?.addEventListener('click', () => {
    applyTheme(document.documentElement.dataset.theme === 'light' ? 'dark' : 'light');
  });
  bindArtifactView();
  bindAgentTabs();
  $('#agent-view').addEventListener('click', (e) => {
    const act = e.target.closest('[data-act]')?.dataset.act;
    if (act === 'agent-back') { closeAgentView(); return; }
    if (act === 'agent-refresh') {
      agentViewer.error = '';
      refreshAgentView();
    }
  });
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !agentViewer.open) return;
    e.preventDefault();
    closeAgentView();
  });
  $('#btn-send').addEventListener('click', () => {
    // 运行中且输入为空时按钮是“停止”；一旦有输入就改为“发送/排队”。
    if (state.running && !composerHasInput()) stop();
    else send();
  });
  $('#btn-new').addEventListener('click', () => { newThread(); showSidebar(false); });
  $('#btn-add-ws').addEventListener('click', () => openPicker(state.cwd));
  $('#ws-tree').addEventListener('scroll', maybeLoadMoreThreads, { passive: true });
  // Permission risk gate (the only modal the merged mode control needs).
  $('#risk-ack').addEventListener('change', (e) => { $('#risk-ok').disabled = !e.target.checked; });
  $('#risk-cancel').addEventListener('click', () => {
    closeRisk();
    state.ddPerm.setValue(appliedPermission);
  });
  $('#risk-ok').addEventListener('click', () => {
    if ($('#risk-ok').disabled) return;
    const value = pendingPerm;
    closeRisk();
    if (value) applyPermission(value);
  });
  $('#risk').addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.stopPropagation();
      closeRisk();
      state.ddPerm.setValue(appliedPermission);
    }
  });

  // Generic confirm/prompt dialog (delete, rename, ...) — replaces window.confirm/prompt.
  $('#dialog-ok').addEventListener('click', confirmDialog);
  $('#dialog-cancel').addEventListener('click', () => closeDialog(null));
  $('#dialog').addEventListener('click', (e) => {
    if (e.target === $('#dialog')) closeDialog(null);
  });
  $('#dialog').addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      closeDialog(null);
      return;
    }
    if (e.key === 'Enter' && dialogMode === 'prompt') {
      e.preventDefault();
      confirmDialog();
      return;
    }
    if (e.key !== 'Tab') return;
    const focusable = [...$('#dialog').querySelectorAll('button:not([disabled]), input:not([hidden]):not([disabled])')];
    if (!focusable.length) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  });

  function openSearch(show) {
    $('#search-box').hidden = !show;
    $('#btn-search').setAttribute('aria-expanded', String(show));
    $('#btn-search').classList.toggle('active', show);
    if (show) {
      const input = $('#thread-search');
      input.focus();
      input.select();
    }
  }
  function closeSearch() {
    const had = !!state.search;
    openSearch(false);
    if (had) {
      $('#thread-search').value = '';
      state.search = '';
      loadThreads({ reset: true }).catch(() => {});
    }
    $('#btn-search').focus();
  }

  const search = $('#thread-search');
  const doSearch = debounce(() => {
    state.search = search.value.trim();
    loadThreads({ reset: true }).catch(() => {});
  }, 280);
  search.addEventListener('input', doSearch);
  $('#btn-search').addEventListener('click', () => openSearch(true));
  $('#search-close').addEventListener('click', () => closeSearch());
  initViewMenu();
  search.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') { e.stopPropagation(); closeSearch(); }
  });

  const tree = $('#ws-tree');
  let wsDrag = null;
  let wsPressAct = false;
  tree.addEventListener('contextmenu', (e) => {
    const row = e.target.closest('.ws-row[data-path]');
    if (!row) return;
    e.preventDefault();
    openCtxMenuAtEvent(e, row, wsMenuItems(row.dataset.path, !wsNodeOf(row.dataset.path)?.synthetic, { terminal: true }));
  });
  tree.addEventListener('pointerdown', (e) => {
    wsPressAct = Boolean(e.target.closest('[data-act], .ws-caret'));
  });
  tree.addEventListener('dragstart', (e) => {
    const row = e.target.closest('.ws-row[data-path]');
    const from = row ? wsRowIndex(row.dataset.path) : -1;
    if (!row || wsPressAct || from < 0 || window.matchMedia('(max-width: 820px)').matches) {
      e.preventDefault();
      return;
    }
    wsDrag = {
      from,
      path: row.dataset.path,
      pinned: Boolean(state.workspaces[from].pinned),
      parent: parentPath(wsTree, row.dataset.path),
    };
    row.classList.add('dragging');
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = 'move';
      try { e.dataTransfer.setData('text/plain', row.dataset.path); } catch { /* ignore */ }
    }
  });
  tree.addEventListener('dragover', (e) => {
    if (!wsDrag) return;
    const row = e.target.closest('.ws-row[data-path]');
    clearWsDropMarks(tree);
    if (!row) return;
    const to = wsRowIndex(row.dataset.path);
    const targetPinned = to >= 0 ? Boolean(state.workspaces[to].pinned) : false;
    const sameParent = parentPath(wsTree, row.dataset.path) === wsDrag.parent;
    if (to < 0 || to === wsDrag.from || targetPinned !== wsDrag.pinned || !sameParent) {
      row.classList.add('drop-blocked');
      return;
    }
    const rect = row.getBoundingClientRect();
    const after = e.clientY > rect.top + rect.height / 2;
    row.classList.add(after ? 'drop-after' : 'drop-before');
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
  });
  tree.addEventListener('drop', (e) => {
    if (!wsDrag) return;
    e.preventDefault();
    const drag = wsDrag;
    wsDrag = null;
    tree.querySelector('.ws-row.dragging')?.classList.remove('dragging');
    const row = e.target.closest('.ws-row[data-path]');
    clearWsDropMarks(tree);
    if (!row) return;
    const to = wsRowIndex(row.dataset.path);
    if (to < 0 || parentPath(wsTree, row.dataset.path) !== drag.parent) return;
    const rect = row.getBoundingClientRect();
    const after = e.clientY > rect.top + rect.height / 2;
    const res = moveWorkspace(state.workspaces, drag.from, to, after);
    if (!res.ok) {
      if (res.error) toast(res.error);
      return;
    }
    const unchanged = res.list.every((w, i) => w === state.workspaces[i]);
    if (unchanged) return;
    const prev = state.workspaces;
    state.workspaces = res.list;
    schedulePaintWorkspaces();
    persistWorkspaceOrder(prev);
  });
  tree.addEventListener('dragend', () => {
    wsDrag = null;
    tree.querySelector('.ws-row.dragging')?.classList.remove('dragging');
    clearWsDropMarks(tree);
  });
  tree.addEventListener('click', (e) => {
    const menuBtn = e.target.closest('[data-act="thread-menu"]');
    if (menuBtn) {
      e.stopPropagation();
      openThreadMenu(menuBtn.dataset.id, menuBtn);
      return;
    }
    const th = e.target.closest('.thread-item[data-id]');
    if (th) {
      closeMsgSearch({ restoreFocus: false });
      resumeThread(th.dataset.id).catch(() => {});
      showSidebar(false);
      return;
    }
    const act = e.target.closest('[data-act]');
    if (act) {
      const p = act.dataset.path;
      if (act.dataset.act === 'ws-menu') {
        e.stopPropagation();
        const rect = act.getBoundingClientRect();
        act.setAttribute('aria-expanded', 'true');
        openCtxMenu(rect.left, rect.bottom + 4, wsMenuItems(p, !wsNodeOf(p)?.synthetic));
      } else if (act.dataset.act === 'toggle') toggleWorkspace(p);
      else if (act.dataset.act === 'new-in') {
        setCwd(p);
        state.expanded[p] = true;
        LS.set('ws-expanded', state.expanded);
        schedulePaintWorkspaces();
        newThread();
        showSidebar(false);
      }
      return;
    }
    // 标题栏整行就是展开/收起开关；切工作区走会话条目或新会话的工作区下拉。
    const row = e.target.closest('.ws-row');
    if (row) toggleWorkspace(row.dataset.path);
  });

  $('#thread-menu').addEventListener('click', (e) => {
    const btn = e.target.closest('[data-menu]');
    if (btn) handleThreadMenu(btn.dataset.menu).catch((err) => toast(err.message));
  });

  // picker
  $('#picker-close').addEventListener('click', closePicker);
  $('#picker-cancel').addEventListener('click', closePicker);
  $('#picker').addEventListener('click', (e) => { if (e.target.id === 'picker') closePicker(); });
  $('#picker-list').addEventListener('click', (e) => {
    const d = e.target.closest('.dir');
    if (d) loadDir(d.dataset.path);
  });
  $('#picker-list').addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); pickerMove(1); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); pickerMove(-1); }
    else if (e.key === 'Enter') {
      e.preventDefault();
      if (picker.index >= 0) loadDir(picker.dirs[picker.index].path);
    }
  });
  $('#picker-quick').addEventListener('click', (e) => {
    const b = e.target.closest('[data-path]');
    if (b) loadDir(b.dataset.path);
  });
  $('#picker-go').addEventListener('click', () => loadDir($('#picker-input').value));
  $('#picker-input').addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); loadDir($('#picker-input').value); }
    else if (e.key === 'ArrowDown') { e.preventDefault(); $('#picker-list').focus(); pickerMove(1); }
  });
  $('#picker').addEventListener('keydown', (e) => {
    if (e.key !== 'Tab') return;
    const focusable = $$('#picker button, #picker input, #picker [tabindex="0"]').filter((el) => !el.disabled && el.offsetParent !== null);
    if (!focusable.length) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  });

  $('#picker-choose').addEventListener('click', async () => {
    if (!picker.path) return;
    const ok = await addWorkspace(picker.path);
    if (ok) {
      closePicker();
      newThread();
      toast('已添加工作区');
      showSidebar(false);
    }
  });

  // messages
  const messages = $('#messages');
  messages.addEventListener('click', (e) => {
    const earlier = e.target.closest('[data-load-earlier]');
    if (earlier) {
      if (state.running) { toast('等当前回合结束再加载更早的消息'); return; }
      loadEarlierTurns();
      return;
    }
    const chip = e.target.closest('[data-prompt]');
    if (chip) {
      $('#input').value = chip.dataset.prompt;
      autosize();
      $('#input').focus();
      return;
    }
    const activityToggle = e.target.closest('[data-act="activity-toggle"]');
    if (activityToggle) {
      toggleActivity(activityToggle.dataset.key);
      return;
    }
    const toolToggle = e.target.closest('[data-act="tool-toggle"]');
    if (toolToggle) {
      const id = 'tool:' + toolToggle.dataset.id;
      openState.set(id, !isOpen(id, false));
      invalidateRailPositions();
      const it = state.items.get(toolToggle.dataset.id);
      if (it) paintItem(it, true);
      return;
    }
    const searchToggle = e.target.closest('[data-act="search-toggle"]');
    if (searchToggle) {
      const id = 'search:' + searchToggle.dataset.id;
      openState.set(id, !isOpen(id, false));
      invalidateRailPositions();
      const it = state.items.get(searchToggle.dataset.id);
      if (it) paintItem(it, true);
      return;
    }
    const agentOpen = e.target.closest('[data-act="agent-open"]');
    if (agentOpen) {
      openAgentView(agentOpen.dataset.thread, agentOpen.dataset.name);
      return;
    }
    const teamToggle = e.target.closest('[data-act="team-toggle"]');
    if (teamToggle) {
      const id = teamToggle.dataset.id;
      openState.set(id, !isOpen(id, true));
      invalidateRailPositions();
      const it = state.items.get(id);
      if (it) paintTeam(it, true);
      return;
    }
    const collabToggle = e.target.closest('[data-act="collab-toggle"]');
    if (collabToggle) {
      const id = 'collab:' + collabToggle.dataset.id;
      openState.set(id, !isOpen(id, false));
      invalidateRailPositions();
      const teamNode = collabToggle.closest('.item.team');
      const it = teamNode && state.items.get(teamNode.dataset.id);
      if (it) paintTeam(it, true);
      return;
    }
    const thinkToggle = e.target.closest('[data-act="think-toggle"]');
    if (thinkToggle) {
      const id = thinkToggle.dataset.id;
      openState.set('think:' + id, !isOpen('think:' + id, false));
      invalidateRailPositions();
      const it = state.items.get(id);
      if (it) paintItem(it, true);
      return;
    }
    const toggle = e.target.closest('[data-act="toggle"]');
    if (toggle) {
      const id = toggle.dataset.id;
      openState.set(id, !isOpen(id, false));
      invalidateRailPositions();
      const it = state.items.get(id);
      if (it) paintItem(it, true);
      return;
    }
    const cmdToggle = e.target.closest('[data-act="cmd-toggle"]');
    if (cmdToggle) {
      const id = cmdToggle.dataset.id;
      openState.set(id, !isOpen(id, false));
      invalidateRailPositions();
      const it = state.items.get(cmdToggle.dataset.itemId);
      if (it) paintItem(it, true);
      return;
    }
    const copyBtn = e.target.closest('[data-copy]');
    if (copyBtn) {
      const code = copyBtn.closest('.code-block-inner')?.querySelector('code');
      if (code) copyText(code.textContent).then(() => toast('已复制代码'));
      return;
    }
    const editBtn = e.target.closest('[data-edit-msg]');
    if (editBtn) {
      const item = state.items.get(editBtn.closest('.item')?.dataset.id);
      if (item) editAndResend(item);
      return;
    }
    const fileRef = e.target.closest('a.fileref, a.artifact-ref');
    if (fileRef) {
      e.preventDefault();
      openFileViewTab(fileRef.dataset.path, fileRef.dataset.line ? Number(fileRef.dataset.line) : null);
      return;
    }
    const copyMsg = e.target.closest('[data-copy-msg]');
    if (copyMsg) {
      const body = copyMsg.closest('.item')?.querySelector('.msg-body');
      if (body) {
        // 复制前剔除「打开方式」按钮等辅助元素；clone 需临时挂入文档，脱离文档的 innerText 会丢段落换行。
        const clone = body.cloneNode(true);
        clone.querySelectorAll('[data-copy-skip]').forEach((n) => n.remove());
        clone.style.position = 'fixed';
        clone.style.left = '-99999px';
        clone.style.top = '0';
        document.body.appendChild(clone);
        const text = clone.innerText;
        clone.remove();
        copyText(text).then(() => toast('已复制消息'));
      }
      return;
    }
    const copyCard = e.target.closest('[data-copy-card]');
    if (copyCard) {
      const card = copyCard.closest('.card');
      const id = card?.dataset.for;
      const it = id ? state.items.get(id) : null;
      if (it && (it.type === 'mcpToolCall' || it.type === 'dynamicToolCall')) {
        copyText(JSON.stringify(it.result ?? it.arguments ?? it.error ?? {}, null, 2)).then(() => toast('已复制'));
        return;
      }
      // 输出可能被折叠/截断，优先从状态里拿完整文本
      const cmd = it ? commandText(it) : (card?.querySelector('.cmd-inline')?.textContent || '');
      const out = it ? (it.aggregatedOutput || '') : (card?.querySelector('.out')?.textContent || '');
      copyText([cmd, out].filter(Boolean).join('\n')).then(() => {
        toast(it && it._outputOmitted > 0 ? '输出过长，已省略中间部分' : '已复制');
      });
      return;
    }
    const img = e.target.closest('img.msg-img');
    if (img) {
      openLightbox(img.dataset.full || img.src);
      return;
    }
    const removeImg = e.target.closest('[data-remove-img]');
    if (removeImg) {
      state.images.splice(Number(removeImg.dataset.removeImg), 1);
      paintAttachments();
      return;
    }
    const removeQueue = e.target.closest('[data-remove-queue]');
    if (removeQueue) {
      state.queue.splice(Number(removeQueue.dataset.removeQueue), 1);
      paintQueue();
    }
  });
  messages.addEventListener('load', (e) => {
    if (e.target?.tagName === 'IMG' && state.nearBottom) scheduleScroll();
  }, true);
  messages.addEventListener('toggle', (e) => {
    const d = e.target;
    if (d.classList?.contains('file-row') && d.dataset.id) {
      openState.set(d.dataset.id, d.open);
      if (d.open) fillFileDiff(d);
      invalidateRailPositions();
    }
  }, true);

  messages.addEventListener('scroll', () => {
    const box = messages;
    const dist = box.scrollHeight - box.scrollTop - box.clientHeight;
    state.nearBottom = dist < 120;
    updateLatest(dist);
  });
  $('#btn-latest').addEventListener('click', () => {
    if (state.historyTailTrimmed && state.threadId) {
      state.nearBottom = true;
      resumeThread(state.threadId).catch(() => {});
      return;
    }
    state.nearBottom = true;
    scrollToBottom(true);
  });

  $('#composer-wrap').addEventListener('click', (e) => {
    const removeImg = e.target.closest('[data-remove-img]');
    if (removeImg) {
      state.images.splice(Number(removeImg.dataset.removeImg), 1);
      paintAttachments();
      return;
    }
    const steerQueue = e.target.closest('[data-steer-queue]');
    if (steerQueue) {
      steerQueueItem(Number(steerQueue.dataset.steerQueue));
      return;
    }
    const removeQueue = e.target.closest('[data-remove-queue]');
    if (removeQueue) {
      state.queue.splice(Number(removeQueue.dataset.removeQueue), 1);
      paintQueue();
    }
  });

  const dropZone = $('#main');
  for (const ev of ['dragenter', 'dragover']) {
    dropZone.addEventListener(ev, (e) => {
      if (![...(e.dataTransfer?.types || [])].includes('Files')) return;
      e.preventDefault();
      dropZone.classList.add('dragging');
    });
  }
  for (const ev of ['dragleave', 'drop']) {
    dropZone.addEventListener(ev, (e) => {
      dropZone.classList.remove('dragging');
      if (ev === 'drop') {
        const files = e.dataTransfer?.files;
        if (files && files.length) { e.preventDefault(); addFiles(files); }
      }
    });
  }

  $('#approvals').addEventListener('click', (e) => handleApprovalClick(e).catch((err) => toast(err.message)));

  // lightbox：滚轮（桌面）+ 双指捏合/单指平移（移动）
  const lightbox = $('#lightbox');
  const lightboxImg = lightbox.querySelector('img');

  lightbox.addEventListener('wheel', (e) => {
    if (lightbox.hidden) return;
    e.preventDefault();
    const anchor = lightboxAnchor(e.clientX, e.clientY);
    const next = lightboxView.scale * Math.exp(-e.deltaY * 0.0015);
    applyLightboxView(zoomAt(lightboxView, anchor, next));
  }, { passive: false });

  lightbox.addEventListener('pointerdown', (e) => {
    if (lightbox.hidden) return;
    lightboxView.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    try { lightbox.setPointerCapture(e.pointerId); } catch { /* 忽略 */ }
    if (lightboxView.pointers.size === 1) {
      lightboxView.downAt = { x: e.clientX, y: e.clientY };
      lightboxView.moved = 0;
      lightboxView.lastClient = { x: e.clientX, y: e.clientY };
      lightboxView.pinch = null;
      lightboxView.lastMid = null;
    } else if (lightboxView.pointers.size === 2) {
      const [a, b] = [...lightboxView.pointers.values()];
      lightboxView.pinch = { scale: lightboxView.scale, dist: distance(a, b) };
      lightboxView.lastMid = midpoint(a, b);
      lightboxView.lastClient = null;
      lightboxView.moved = Math.max(lightboxView.moved, 10); // 双指一律算手势
    }
    paintLightbox();
  });

  lightbox.addEventListener('pointermove', (e) => {
    if (lightbox.hidden) return;
    if (!lightboxView.pointers.has(e.pointerId)) return;
    lightboxView.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (lightboxView.downAt) {
      const d = Math.hypot(e.clientX - lightboxView.downAt.x, e.clientY - lightboxView.downAt.y);
      if (d > lightboxView.moved) lightboxView.moved = d;
    }
    if (lightboxView.pointers.size >= 2 && lightboxView.pinch && lightboxView.lastMid) {
      const [a, b] = [...lightboxView.pointers.values()];
      const dist = distance(a, b);
      const mid = midpoint(a, b);
      const nextScale = pinchScale(lightboxView.pinch.scale, lightboxView.pinch.dist, dist);
      let view = zoomAt(lightboxView, lightboxAnchor(mid.x, mid.y), nextScale);
      // 中点移动 = 平移：手指整体挪动时图片跟着走
      view = {
        ...view,
        x: view.x + (mid.x - lightboxView.lastMid.x),
        y: view.y + (mid.y - lightboxView.lastMid.y),
      };
      lightboxView.lastMid = mid;
      applyLightboxView(view);
      return;
    }
    if (lightboxView.pointers.size === 1 && lightboxView.scale > 1.001 && lightboxView.lastClient) {
      const dx = e.clientX - lightboxView.lastClient.x;
      const dy = e.clientY - lightboxView.lastClient.y;
      lightboxView.lastClient = { x: e.clientX, y: e.clientY };
      applyLightboxView({ scale: lightboxView.scale, x: lightboxView.x + dx, y: lightboxView.y + dy });
    } else {
      lightboxView.lastClient = { x: e.clientX, y: e.clientY };
    }
  });

  const endLightboxPointer = (e) => {
    if (!lightboxView.pointers.has(e.pointerId)) return;
    lightboxView.pointers.delete(e.pointerId);
    try {
      if (lightbox.hasPointerCapture?.(e.pointerId)) lightbox.releasePointerCapture(e.pointerId);
    } catch { /* 忽略 */ }
    if (lightboxView.pointers.size === 1) {
      // 双指变单指：以剩下那根手指为新锚点继续平移，避免跳变
      const [p] = [...lightboxView.pointers.values()];
      lightboxView.pinch = { scale: lightboxView.scale, dist: 0 };
      lightboxView.lastMid = null;
      lightboxView.lastClient = { x: p.x, y: p.y };
      return;
    }
    if (lightboxView.pointers.size === 0) {
      lightboxView.pinch = null;
      lightboxView.lastMid = null;
      lightboxView.lastClient = null;
      lightboxView.downAt = null;
      if (lightboxView.moved > 6) lightboxView.draggedAt = performance.now();
      if (lightboxView.scale <= 1.001) {
        lightboxView.scale = 1;
        lightboxView.x = 0;
        lightboxView.y = 0;
      }
      paintLightbox();
    }
  };
  lightbox.addEventListener('pointerup', endLightboxPointer);
  lightbox.addEventListener('pointercancel', endLightboxPointer);

  lightbox.addEventListener('click', (e) => {
    if (lightboxView.moved > 6) return;                              // 手势后不关闭
    if (performance.now() - lightboxView.draggedAt < 250) return;
    if (lightboxView.scale > 1.001 && e.target === lightboxImg) return;
    closeLightbox();
  });
  lightbox.addEventListener('dblclick', (e) => {
    if (lightboxView.scale > 1.001) {
      e.preventDefault();
      resetLightbox();
    }
  });
  // 双指手势默认会被浏览器拿去缩放页面；遮罩层用 CSS touch-action: none 拦掉，
  // 这里再兜一层，避免手势过程中的滚动/回弹干扰。
  lightbox.addEventListener('touchmove', (e) => {
    if (lightbox.hidden) return;
    e.preventDefault();
  }, { passive: false });
  lightboxImg.addEventListener('dragstart', (e) => e.preventDefault());

  // mobile
  $('#btn-menu').addEventListener('click', () => showSidebar(!$('#sidebar').classList.contains('open')));
  $('#btn-sidebar-close').addEventListener('click', () => showSidebar(false));
  $('#backdrop').addEventListener('click', () => showSidebar(false));

  // global shortcuts
  document.addEventListener('keydown', (e) => {
    const meta = e.metaKey || e.ctrlKey;
    const target = e.target;
    const inMsgSearch = target?.closest?.('#msg-search');
    const inQuickSwitch = target?.closest?.('#quick-switch');
    if (inMsgSearch || inQuickSwitch) {
      if (meta && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (quickSwitchState.open) quickSwitchInput?.select();
        else openQuickSwitch();
      }
      return;
    }

    if (e.key === 'Escape') {
      if (!$('#msg-search').hidden) closeMsgSearch();
      else if (quickSwitchState.open) closeQuickSwitch();
      else if (!$('#settings').hidden) closeSettings();
      else if (!$('#dialog').hidden) closeDialog(null);
      else if (!$('#lightbox').hidden) closeLightbox();
      else if (!$('#ctx-menu').hidden) hideCtxMenu();
      else if (fp.full) setFpFull(false);
      else if (!$('#filepanel').hidden) setFilePanel(false);
      else if (!$('#search-box').hidden) closeSearch();
      else if (!$('#picker').hidden) closePicker();
      else if (!$('#thread-menu').hidden) $('#thread-menu').hidden = true;
      else if (isMobile() && $('#sidebar').classList.contains('open')) showSidebar(false);
      else if (!$('#error-banner').hidden) hideErrorBanner();
      else if (state.pending.size) declineTopApproval();
      return;
    }

    if (meta && e.key.toLowerCase() === 'f') {
      if (isEditableTarget(target) || quickSwitchState.open) return;
      e.preventDefault();
      if (msgSearchState.open) msgSearchInput?.focus();
      else openMsgSearch();
      return;
    }

    if (!meta && e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')
        && !isEditableTarget(target)
        && !document.body.classList.contains('side-collapsed')
        && !(window.innerWidth <= 820 && !$('#sidebar').classList.contains('open'))
        && $('#msg-search').hidden && !quickSwitchState.open) {
      const delta = e.key === 'ArrowUp' ? -1 : 1;
      if (maybeSwitchAdjacentSession(delta)) e.preventDefault();
      return;
    }

    if (!meta) return;
    if (e.key.toLowerCase() === 'n') { e.preventDefault(); newThread(); }
    else if (e.key.toLowerCase() === 'k') { e.preventDefault(); openQuickSwitch(); }
    else if (e.key === '.') {
      if (state.running) { e.preventDefault(); stop(); }
    } else if (e.key === 'Enter') {
      e.preventDefault();
      send();
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) return;
    clearDoneUnread(state.threadId);
    flushPendingPaint();
    if (state.uiDirty) {
      state.uiDirty = false;
      paintWorkspaces();
      paintHeader();
      updateStatus();
      paintConn(lastConnPaint.ok, lastConnPaint.note);
    }
    const age = Date.now() - (state.lastSseAt || 0);
    refreshBranch();
    pokeSse();
    // Safari freezes background pages and may suspend the SharedWorker; events
    // that occurred while we were away can be gone. Pull the thread once on
    // return instead of trusting the stale "已连接" badge.
    if (state.threadId && (!state.connected || state.running || age > 8000)) {
      syncActiveThread({ merge: true }).catch(() => {});
    }
    refreshPending().catch(() => {});
  });
  // Back/forward-cache restores do not replay missed SSE frames. Reconnect and
  // merge the persisted turns so the answer that finished while away appears.
  window.addEventListener('pageshow', (e) => {
    if (!e.persisted) return;
    connectSSE(true);
    pokeSse();
    if (state.threadId) syncActiveThread({ merge: true }).catch(() => {});
    refreshPending().catch(() => {});
    refreshBranch();
  });
  window.addEventListener('online', () => {
    pokeSse();
    if (state.threadId) syncActiveThread({ merge: true }).catch(() => {});
  });
  document.addEventListener('resume', () => {
    pokeSse();
    if (state.threadId) syncActiveThread({ merge: true }).catch(() => {});
  });
}

/* ------------------------------------------------------------------ entry */

// 内存/渲染诊断：只读计数，不返回任何会话正文，控制台可随时调用。
window.cdxDiag = () => diagSnapshot({
  state,
  markdownCache: markdownHtmlCache,
  doc: typeof document !== 'undefined' ? document : null,
});

// 诊断入口：仅在 URL 带 ?debug=1 时暴露，方便在浏览器里排查渲染问题。
if (new URLSearchParams(location.search).has('debug')) {
  window.__cdxDebug = {
    state, fp, renderChanges, paintItem, openState, paintStats,
    paintBranch, refreshBranch,
    fullSessionItems,
    onNotification, addSystemNote, upsertItem, updateTurnCount,
    upsertThread, threadGroups, paintWorkspaces, loadThreads,
    handleEvent, applySseFrame, syncActiveThread, mergeFromThread, connectSSE, pokeSse,
    paintAgentTabs, artifactTotal, artifactTurnsView, setConvoView, convoView,
    openFileViewTab, applyTheme, refreshActiveFpTab,
  };
}

restoreUiShell();
initPhoneLandscape();

// bridge 监听要在任何 iframe 出现前就位（右栏恢复可能早于 boot 完成）。
initMd2xBridge();

// 早于 boot() 注册：Chrome 可能在首屏加载完就派发 beforeinstallprompt，
// 等 bootstrap 跑完再挂监听就收不到这个一次性事件了。
initInstall();

// 软键盘会把底部输入区盖住，启动时就接上可视视口监听。
initVisualViewport();
initViewportUnitRefresh();

boot().then(() => {
  initFileTree();
  initSidebarCollapse();
  initResizers();
  initTurnRail();
  // 面板恢复时保留上次的标签，再按当前 cwd 真正加载内容。
  if (fp.open) openFilePanel();
}).catch((err) => showFatal(err.message || String(err)));
