import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const root = new URL('../', import.meta.url);
const read = (path) => readFile(new URL(path, root), 'utf8');

test('产品展示名统一为全大写 CDX', async () => {
  const paths = [
    'public/index.html',
    'public/app.js',
    'public/md.js',
    'public/sse-worker.js',
    'internal/web/server.go',
    'internal/appserver/client.go',
    'internal/brandicon/icon.go',
    'cmd/cdx/main.go',
    'README.md',
    'docs/wsl.md',
    'LICENSE',
    'docs/assets/readme/architecture.svg',
  ];
  const files = await Promise.all(paths.map(async (path) => [path, await read(path)]));
  const byPath = Object.fromEntries(files);

  assert.match(byPath['public/index.html'], /<title>CDX<\/title>/);
  assert.match(byPath['public/index.html'], /正在启动 CDX/);
  assert.match(byPath['public/index.html'], /<span>CDX<\/span>/);
  assert.match(byPath['public/app.js'], /打不开 CDX/);
  assert.match(byPath['public/app.js'], /· CDX`/);
  assert.match(byPath['internal/web/server.go'], /"name":\s+"CDX"/);
  assert.match(byPath['internal/web/server.go'], /"short_name":\s+"CDX"/);
  assert.match(byPath['internal/web/server.go'], /CDX v%s 已启动/);
  assert.match(byPath['internal/appserver/client.go'], /"title":\s+"CDX"/);
  assert.match(byPath['cmd/cdx/main.go'], /cdx %s \(CDX\)/);
  assert.match(byPath['README.md'], /^#\s+CDX\b/m);

  for (const [path, text] of files) {
    assert.doesNotMatch(text, /Codex Web|CODEX WEB|codex web|Code Web/, `${path} 仍包含旧产品名`);
  }
});

test('新会话页和会话输入框使用 AI 称呼', async () => {
  const html = await read('public/index.html');
  const js = await read('public/app.js');

  assert.ok(html.includes('placeholder="给 AI 派个活…（/ 或 $ 技能，@ 文件）"'));
  assert.ok(!html.includes('给 Codex 派个活'));
  assert.ok(js.includes('<h2>让 AI 动手</h2>'));
  assert.ok(!js.includes('让 Codex 动手'));
});
