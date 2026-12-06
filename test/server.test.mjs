import test, { before, after } from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const TOKEN = 'test-token-123';
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'codex-web-test-'));
const stateDir = path.join(tmp, 'state');
const workDir = path.join(tmp, 'work');
const fakeLog = path.join(tmp, 'fake.log');
fs.mkdirSync(path.join(workDir, 'sub'), { recursive: true });
fs.writeFileSync(path.join(workDir, 'alpha.js'), '// alpha\n');
fs.writeFileSync(path.join(workDir, 'sub', 'beta.md'), '# beta\n');
const VERSION = JSON.parse(fs.readFileSync(path.join(ROOT, 'package.json'), 'utf8')).version;

let proc;
let base;
let serverOut = '';

function headers(extra = {}) {
  return { 'X-Auth-Token': TOKEN, 'X-Codex-Web': '1', 'Content-Type': 'application/json', ...extra };
}

async function getJson(p, opts = {}) {
  const res = await fetch(base + p, { headers: { 'X-Auth-Token': TOKEN, ...(opts.headers || {}) } });
  return { status: res.status, body: await res.json().catch(() => null) };
}

async function postJson(p, body, opts = {}) {
  const res = await fetch(base + p, {
    method: 'POST',
    headers: { ...headers(), ...(opts.headers || {}) },
    body: JSON.stringify(body),
  });
  return { status: res.status, body: await res.json().catch(() => null) };
}

function sseReader(signal) {
  return fetch(base + '/api/events', { headers: { 'X-Auth-Token': TOKEN }, signal });
}

async function readUntil(reader, needle, timeoutMs = 4000) {
  const decoder = new TextDecoder();
  let text = '';
  const started = Date.now();
  while (Date.now() - started < timeoutMs) {
    const { value, done } = await Promise.race([
      reader.read(),
      new Promise((_, reject) => setTimeout(() => reject(new Error('SSE timeout waiting for ' + needle)), timeoutMs)),
    ]);
    if (done) break;
    text += decoder.decode(value, { stream: true });
    if (text.includes(needle)) return text;
  }
  throw new Error(`SSE did not contain ${needle}; got: ${text.slice(-800)}`);
}

before(async () => {
  proc = spawn(process.execPath, [path.join(ROOT, 'server.mjs')], {
    env: {
      ...process.env,
      PORT: '0',
      CODEX_WEB_TOKEN: TOKEN,
      CODEX_WEB_NO_OPEN: '1',
      CODEX_WEB_STATE_DIR: stateDir,
      CODEX_WEB_CWD: workDir,
      CODEX_BIN: path.join(ROOT, 'test', 'fake-codex.mjs'),
      CODEX_HOME: path.join(tmp, 'codex-home'),
      FAKE_LOG: fakeLog,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  proc.stderr.on('data', (d) => { serverOut += String(d); });
  base = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('server did not start: ' + serverOut)), 8000);
    proc.stdout.on('data', (d) => {
      serverOut += String(d);
      const m = serverOut.match(/http:\/\/127\.0\.0\.1:(\d+)\/\?token=/);
      if (m) { clearTimeout(timer); resolve(`http://127.0.0.1:${m[1]}`); }
    });
    proc.on('exit', (code) => reject(new Error(`server exited ${code}: ${serverOut}`)));
  });
});

after(async () => {
  try { await fetch(base + '/api/shutdown', { method: 'POST', headers: headers() }); } catch { /* ignore */ }
  await new Promise((r) => setTimeout(r, 300));
  if (proc && !proc.killed) proc.kill('SIGKILL');
  fs.rmSync(tmp, { recursive: true, force: true });
});

test('serves the UI without auth and rejects API calls without a token', async () => {
  const page = await fetch(base + '/');
  assert.equal(page.status, 200);
  assert.match(await page.text(), /Codex Web/);

  const res = await fetch(base + '/api/bootstrap');
  assert.equal(res.status, 401);
});

test('rejects state-changing requests without the CSRF header', async () => {
  const res = await fetch(base + '/api/rpc', {
    method: 'POST',
    headers: { 'X-Auth-Token': TOKEN, 'Content-Type': 'application/json' },
    body: JSON.stringify({ method: 'thread/list', params: {} }),
  });
  assert.equal(res.status, 403);
});

test('bootstrap exposes models, account and workspace state', async () => {
  const { status, body } = await getJson('/api/bootstrap');
  assert.equal(status, 200);
  assert.equal(body.ok, true);
  assert.equal(body.version, VERSION);
  assert.equal(body.account.email, 'test@example.com');
  assert.equal(body.models[0].value, 'fake-model');
  assert.deepEqual(body.models[0].efforts, ['low', 'high']);
  assert.equal(body.rateLimits.primary.usedPercent, 12);
});

test('file completion lists files from the workspace', async () => {
  const all = await getJson('/api/files?q=');
  assert.equal(all.status, 200);
  assert.equal(all.body.ok, true);
  assert.deepEqual(all.body.files.sort(), ['alpha.js', 'sub/beta.md']);

  const filtered = await getJson('/api/files?q=' + encodeURIComponent('beta'));
  assert.deepEqual(filtered.body.files, ['sub/beta.md']);

  const missing = await getJson('/api/files?cwd=' + encodeURIComponent(path.join(tmp, 'nope')));
  assert.equal(missing.body.ok, false);
});

test('proxy RPC is allowlisted', async () => {
  const allowed = await postJson('/api/rpc', { method: 'thread/list', params: { limit: 5 } });
  assert.equal(allowed.body.ok, true);
  assert.equal(allowed.body.result.data[0].id, 't1');

  const denied = await postJson('/api/rpc', { method: 'dangerous/method', params: {} });
  assert.equal(denied.status, 403);
});

test('approval round-trip works and is audited', async () => {
  const ac = new AbortController();
  const es = await sseReader(ac.signal);
  assert.equal(es.status, 200);
  const reader = es.body.getReader();
  const decoder = new TextDecoder();
  let seen = '';
  const waitFor = async (needle, timeoutMs = 4000) => {
    if (seen.includes(needle)) return seen;
    const started = Date.now();
    while (Date.now() - started < timeoutMs) {
      const { value, done } = await Promise.race([
        reader.read(),
        new Promise((_, reject) => setTimeout(() => reject(new Error('SSE timeout waiting for ' + needle)), timeoutMs)),
      ]);
      if (done) break;
      seen += decoder.decode(value, { stream: true });
      if (seen.includes(needle)) return seen;
    }
    throw new Error(`SSE did not contain ${needle}; got: ${seen.slice(-800)}`);
  };

  await waitFor('"type":"hello"');
  const turn = await postJson('/api/rpc', {
    method: 'turn/start',
    params: { threadId: 't1', input: [{ type: 'text', text: 'hi' }] },
  });
  assert.equal(turn.body.ok, true);

  const sse = await waitFor('"type":"request"');
  const dataLine = sse.split('\n').filter((l) => l.startsWith('data: ')).map((l) => l.slice(6)).find((l) => l.includes('"type":"request"'));
  const event = JSON.parse(dataLine);
  assert.equal(event.id, 900);
  assert.equal(event.threadId, 't1');

  const pending = await getJson('/api/pending');
  assert.equal(pending.body.pending.length, 1);

  const resp = await postJson('/api/respond', { id: 900, result: { decision: 'accept' } });
  assert.equal(resp.body.ok, true);

  await waitFor('request/resolved');
  await waitFor('turn/completed');

  const audit = fs.readFileSync(path.join(stateDir, 'audit.jsonl'), 'utf8');
  assert.match(audit, /"kind":"approval"/);
  assert.match(audit, /decision/);
  assert.match(audit, /accept/);

  ac.abort();
});

test('resume returns settings and paginated history', async () => {
  const resume = await postJson('/api/rpc', { method: 'thread/resume', params: { threadId: 't1', excludeTurns: true } });
  assert.equal(resume.body.ok, true);
  assert.equal(resume.body.result.model, 'fake-model');
  assert.equal(resume.body.result.sandbox, 'workspace-write');

  const turns = await postJson('/api/rpc', { method: 'thread/turns/list', params: { threadId: 't1', limit: 100, sortDirection: 'asc', itemsView: 'full' } });
  assert.equal(turns.body.ok, true);
  assert.ok(Array.isArray(turns.body.result.data));
});

test('respond rejects unknown or already-resolved ids', async () => {
  const res = await postJson('/api/respond', { id: 123456, result: { decision: 'accept' } });
  assert.equal(res.status, 409);
});

test('workspace add/remove is persisted atomically', async () => {
  const add = await postJson('/api/workspaces', { op: 'add', path: workDir });
  assert.equal(add.body.ok, true);
  const realWork = fs.realpathSync.native(workDir);
  assert.ok(add.body.workspaces.some((w) => w.path === realWork && w.exists));

  const state = JSON.parse(fs.readFileSync(path.join(stateDir, 'workspaces.json'), 'utf8'));
  assert.equal(state.version, 2);
  assert.ok(state.workspaces.some((w) => w.path === realWork));

  const remove = await postJson('/api/workspaces', { op: 'remove', path: workDir });
  assert.equal(remove.body.ok, true);
  assert.ok(remove.body.hidden.includes(realWork));
});

test('image upload can be written and read back', async () => {
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAFgwJ/lC3G0AAAAABJRU5ErkJggg==', 'base64');
  const res = await fetch(base + '/api/upload', {
    method: 'POST',
    headers: { 'X-Auth-Token': TOKEN, 'X-Codex-Web': '1', 'Content-Type': 'image/png' },
    body: png,
  });
  assert.equal(res.status, 200);
  const j = await res.json();
  assert.equal(j.ok, true);
  assert.match(j.name, /^[a-f0-9]{64}\.png$/);
  assert.ok(fs.existsSync(j.path));

  const img = await fetch(base + j.url, { headers: { 'X-Auth-Token': TOKEN } });
  assert.equal(img.status, 200);
  assert.equal(img.headers.get('content-type'), 'image/png');
});

test('thread rename / archive / delete go through the app-server', async () => {
  const rename = await postJson('/api/threads/rename', { threadId: 't1', name: '新名字' });
  assert.equal(rename.body.ok, true);

  const archive = await postJson('/api/threads/archive', { threadId: 't1', archived: true });
  assert.equal(archive.body.ok, true);
  const list = await getJson('/api/threads');
  assert.ok(!list.body.data.some((t) => t.id === 't1'));

  const unarchive = await postJson('/api/threads/archive', { threadId: 't1', archived: false });
  assert.equal(unarchive.body.ok, true);

  const logs = fs.readFileSync(fakeLog, 'utf8');
  assert.match(logs, /thread\/name\/set/);
  assert.match(logs, /thread\/archive/);
});
