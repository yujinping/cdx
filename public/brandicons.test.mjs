import test from 'node:test';
import assert from 'node:assert/strict';

import { themeIcon, panelIcon } from './brandicons.js';

test('themeIcon：浅色返回太阳（圆 + 光芒）', () => {
  const svg = themeIcon('light');
  assert.match(svg, /^<svg viewBox="0 0 24 24"/);
  assert.match(svg, /<circle cx="12" cy="12"/);
  assert.match(svg, /aria-hidden="true"/);
});

test('themeIcon：深色与缺省返回月亮（无圆）', () => {
  for (const t of ['dark', undefined, '', 'system']) {
    const svg = themeIcon(t);
    assert.match(svg, /^<svg viewBox="0 0 24 24"/);
    assert.doesNotMatch(svg, /<circle/);
    assert.match(svg, /aria-hidden="true"/);
  }
});

test('themeIcon：只输出 svg 本身，不含换行与脚本', () => {
  for (const t of ['light', 'dark']) {
    const svg = themeIcon(t);
    assert.equal(svg.includes('\n'), false);
    assert.doesNotMatch(svg, /<script|onerror=/i);
  }
});

test('panelIcon：关闭窄条在右，打开换成左栏镜像（窄条在左）', () => {
  const closed = panelIcon(false);
  const open = panelIcon(true);
  assert.match(closed, /<rect x="3\.5" y="4\.5" width="17" height="15"/);
  assert.match(closed, /M15\.5 4\.5v15/);
  assert.match(open, /<rect x="3\.5" y="4\.5" width="17" height="15"/);
  assert.match(open, /M8\.5 4\.5v15/);
  assert.notEqual(closed, open);
});

test('index.html：左抽屉收起按钮与胶囊互为镜像（窄条右 / 窄条左）', async () => {
  const { readFile } = await import('node:fs/promises');
  const html = await readFile(new URL('./index.html', import.meta.url), 'utf8');
  const collapse = html.match(/id="btn-collapse"[\s\S]{0,260}?<\/button>/);
  const capsule = html.match(/id="capsule"[\s\S]{0,260}?<\/button>/);
  assert.ok(collapse, '缺少 #btn-collapse');
  assert.ok(capsule, '缺少 #capsule');
  assert.match(collapse[0], /M15\.5 4\.5v15/);
  assert.doesNotMatch(collapse[0], /M8\.5 4\.5v15/);
  assert.match(capsule[0], /M8\.5 4\.5v15/);
  assert.doesNotMatch(capsule[0], /M15\.5 4\.5v15/);
  assert.match(collapse[0], /<rect x="3\.5" y="4\.5" width="17" height="15"/);
  assert.match(capsule[0], /<rect x="3\.5" y="4\.5" width="17" height="15"/);
});

test('style.css：抽屉类面板图标统一 1.8 描边', async () => {
  const { readFile } = await import('node:fs/promises');
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  const rule = css.match(/\.capsule svg,\s*#btn-collapse svg,\s*#btn-files svg\s*\{[^}]*\}/);
  assert.ok(rule, '缺少抽屉类面板图标的统一描边规则');
  assert.match(rule[0], /stroke-width:\s*1\.8/);
});

test('workspaceIcon：24 viewBox 描边盒子，14×14 与分支图标同规格', async () => {
  const { workspaceIcon } = await import('./brandicons.js');
  const svg = workspaceIcon();
  assert.match(svg, /^<svg viewBox="0 0 24 24"/);
  assert.match(svg, /width="14"/);
  assert.match(svg, /height="14"/);
  assert.match(svg, /fill="none"/);
  assert.match(svg, /stroke-width="2"/);
  assert.match(svg, /M21 8a2 2 0 0 0-1-1\.73/);
  assert.match(svg, /M12 22V12/);
  assert.doesNotMatch(svg, /<script|onerror=/i);
});

test('index.html：只读工作区图标为占位，旧实心文件夹已移除', async () => {
  const { readFile } = await import('node:fs/promises');
  const html = await readFile(new URL('./index.html', import.meta.url), 'utf8');
  assert.match(html, /id="ws-ro-ico"/);
  assert.doesNotMatch(html, /M1\.8 4\.4h4\.2/);
});

test('style.css：分支行图标统一 14×14', async () => {
  const { readFile } = await import('node:fs/promises');
  const css = await readFile(new URL('./style.css', import.meta.url), 'utf8');
  assert.match(css, /\.branch-dd \.dd-ico svg\s*\{[^}]*width:\s*14px[^}]*height:\s*14px/);
  assert.match(css, /\.branch-ro \.branch-ico\s*\{[^}]*width:\s*14px[^}]*height:\s*14px/);
  assert.match(css, /#ws-ro-ico svg\s*\{[^}]*width:\s*14px[^}]*height:\s*14px/);
});
