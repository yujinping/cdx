import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const read = (p) => readFileSync(path.join(root, p), 'utf8');

test('index.html ships the settings, terminal and theme controls', () => {
  const html = read('public/index.html');
  for (const id of ['settings-modal', 'term-modal', 'btn-theme', 'btn-term', 'btn-settings', 'set-providers', 'set-mcp', 'mcp-form', 'mcp-name', 'mcp-target', 'mcp-save']) {
    assert.ok(html.includes(`id="${id}"`), `missing #${id}`);
  }
  // The theme must be chosen before first paint, otherwise light users see a dark flash.
  assert.ok(html.indexOf("localStorage.getItem('codex-web:theme')") < html.indexOf('<body>'));
});

test('app.js keeps the edit, file-link, terminal and settings entry points', () => {
  const js = read('public/app.js');
  for (const fn of ['editAndResend', 'linkifyFileRefs', 'openFileRef', 'openSettings', 'startTerm', 'sendTerm', 'otherTabBusy']) {
    assert.ok(js.includes(`function ${fn}`) || js.includes(`async function ${fn}`), `missing ${fn}`);
  }
  assert.ok(js.includes("BroadcastChannel('codex-web')"));
  assert.ok(js.includes("'/api/exec'") && js.includes("'/api/open'"));
  assert.ok(js.includes("'/api/mcp'"));
  assert.ok(js.includes('new SharedWorker') , 'missing shared SSE worker');
  assert.ok(js.includes("sse-worker.js"));
  assert.ok(read('public/sse-worker.js').includes('EventSource'));
});

test('server whitelists the RPC methods used by the new panels', () => {
  const server = read('server.mjs');
  for (const method of ['modelProvider/list', 'modelProvider/default/set', 'mcpServerStatus/list', 'config/mcpServer/reload', 'command/exec', 'command/exec/write', 'command/exec/terminate']) {
    assert.ok(server.includes(`'${method}'`), `missing ${method}`);
  }
  assert.ok(server.includes("/api/mcp"), 'missing MCP management route');

  assert.match(server, /const VERSION = '[^']+'/);
  assert.match(read('public/style.css'), /#topbar[\s\S]*?background: var\(--topbar-bg\)/);
});
