import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const read = (p) => readFileSync(path.join(root, p), 'utf8');

test('index.html ships the file tree, capsule and theme controls', () => {
  const html = read('public/index.html');
  for (const id of ['filepanel', 'fp-tree', 'fp-refresh', 'fp-close', 'btn-files', 'capsule', 'btn-collapse', 'ctx-menu', 'btn-theme', 'turn-rail', 'rail-track', 'rail-preview', 'cli-ver', 'side-resizer', 'fp-resizer', 'fp-tab-files', 'fp-tab-changes', 'fp-changes']) {
    assert.ok(html.includes(`id="${id}"`), `missing #${id}`);
  }
  for (const removed of ['term-modal', 'settings-modal']) {
    assert.ok(!html.includes(`id="${removed}"`), `${removed} should be gone`);
  }
  // The theme must be chosen before first paint, otherwise light users see a dark flash.
  assert.ok(html.indexOf("localStorage.getItem('codex-web:theme')") < html.indexOf('<body>'));
});

test('app.js keeps the file tree, context menu and collapse entry points', () => {
  const js = read('public/app.js');
  for (const fn of ['editAndResend', 'linkifyFileRefs', 'openFileRef', 'toggleFilePanel', 'insertMention', 'openCtxMenu', 'setSidebarCollapsed', 'otherTabBusy', 'renderTurnRail', 'jumpToTurn', 'showRailPreview', 'loadCliVersion', 'initResizers', 'attachResizer', 'applyFileTab', 'renderChanges']) {
    assert.ok(js.includes(`function ${fn}`) || js.includes(`async function ${fn}`), `missing ${fn}`);
  }
  assert.ok(js.includes("BroadcastChannel('codex-web')"));
  assert.ok(js.includes("'/api/open'"));
  assert.ok(js.includes("'/api/fs?files=1"));
  assert.ok(!js.includes("'/api/exec'"));
  assert.ok(js.includes('new SharedWorker'), 'missing shared SSE worker');
  assert.ok(js.includes('sse-worker.js'));
  assert.ok(read('public/sse-worker.js').includes('EventSource'));
});

test('server exposes file listing and external-tool opening, not a terminal', () => {
  const server = read('server.mjs');
  assert.ok(server.includes("'/api/fs'"));
  assert.ok(server.includes("withFiles"));
  assert.ok(server.includes("'/api/open'"));
  assert.ok(server.includes("'/api/codex-version'"));
  for (const app of ["zed", "code", "finder", "default"]) {
    assert.ok(server.includes(`${app}:`), `missing opener ${app}`);
  }
  assert.ok(!server.includes("'/api/exec'"), 'terminal route should be gone');
  assert.ok(!server.includes("'/api/mcp'"), 'MCP management should be gone');
  assert.match(server, /const VERSION = '[^']+'/);
  assert.match(read('public/style.css'), /#topbar[\s\S]*?background: var\(--topbar-bg\)/);
});


test('layout: resizable sidebars, panel tabs and folded command output', () => {
  const css = read('public/style.css');
  const js = read('public/app.js');
  assert.ok(css.includes('min-width: 240px'), 'left sidebar hard minimum');
  assert.ok(/\.filepanel[\s\S]*?min-width: 280px/.test(css), 'right panel hard minimum');
  assert.ok(css.includes('.resizer'), 'resizer styles');
  assert.ok(css.includes('.fp-tab.active::after'), 'tab indicator');
  assert.ok(js.includes("out:${it.id}"), 'per-command fold state');
  assert.ok(js.includes('data-out-id'));
  assert.ok(!js.includes('<details class="out-fold" open>'), 'finished commands must start collapsed');
  assert.ok(js.includes('collectChanges(state.order, state.items)'), 'changes tab sources fileChange items');
  assert.ok(read('public/changes.js').includes("it.type !== 'fileChange'"));
  assert.ok(js.includes("LS.set('fp-tab'"), 'remember active tab');
});
