import test from 'node:test';
import assert from 'node:assert/strict';

import { compatibleOpeners, currentOpener } from './openers.js';

const catalog = [
  { id: 'code', label: 'VS Code', kind: 'general' },
  { id: 'default', label: '系统默认应用', kind: 'general' },
  { id: 'browser-chrome', label: 'Chrome', kind: 'browser', defaultBrowser: true },
  { id: 'browser-safari', label: 'Safari', kind: 'browser' },
];

test('HTML 默认优先系统默认浏览器，普通文件完全排除浏览器', () => {
  const html = compatibleOpeners(catalog, '/w/demo.HTML');
  assert.deepEqual(html.map((o) => o.id), ['browser-chrome', 'browser-safari', 'code', 'default']);
  assert.equal(currentOpener('/w/demo.html', catalog, {}, 'code'), 'browser-chrome');
  const js = compatibleOpeners(catalog, '/w/app.js');
  assert.deepEqual(js.map((o) => o.id), ['code', 'default']);
  assert.equal(currentOpener('/w/app.js', catalog, { html: 'browser-safari' }, 'code'), 'code');
});

test('主动选择只影响对应类型，失联后回退自动值', () => {
  assert.equal(currentOpener('/w/a.html', catalog, { html: 'code' }, 'code'), 'code');
  assert.equal(currentOpener('/w/a.html', catalog, { html: 'missing' }, 'code'), 'browser-chrome');
  assert.equal(currentOpener('/w/a.go', catalog, { files: 'default' }, 'code'), 'default');
});

test('无法识别默认浏览器时使用默认回退项，菜单仍有可选应用', () => {
  const noDefault = catalog.filter((o) => !o.defaultBrowser);
  assert.equal(currentOpener('/w/a.htm', noDefault, {}, 'code'), 'browser-safari');
  assert.equal(compatibleOpeners([], '/w/a.html')[0].id, 'browser-default');
});

test('HTML 和普通文件默认选择分别保存，选系统默认浏览器表示恢复自动跟随', async () => {
  const js = await import('node:fs/promises').then((fs) => fs.readFile(new URL('./app.js', import.meta.url), 'utf8'));
  assert.match(js, /\/api\/openers\/default/);
  assert.match(js, /defaultBrowser[\s\S]*automatic \? '' : app/);
  assert.match(js, /currentOpener\(tab\.path\)/);
  assert.match(js, /openerControlHtml\(a\.abs, null, name\)/);
});
