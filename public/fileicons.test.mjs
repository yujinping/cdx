import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { conventionalFileBadge, conventionalFileRole } from './fileicons.js';

test('约定文件图标：代理说明使用固定文件名', () => {
  assert.equal(conventionalFileRole('AGENTS.md'), 'agent');
  assert.equal(conventionalFileRole('agents.MD'), 'agent');
  assert.equal(conventionalFileRole('CLAUDE.md'), 'agent');
  assert.equal(conventionalFileRole('GEMINI.md'), 'agent');
});

test('约定文件图标：代理说明用短标记区分同类固定名称', () => {
  assert.equal(conventionalFileBadge('AGENTS.md'), 'AI');
  assert.equal(conventionalFileBadge('CLAUDE.md'), 'CL');
  assert.equal(conventionalFileBadge('GEMINI.md'), 'GM');
  assert.equal(conventionalFileBadge('README.md'), null);
});

test('约定文件图标：仓库文档识别无后缀和文档扩展名版本', () => {
  assert.equal(conventionalFileRole('README'), 'readme');
  assert.equal(conventionalFileRole('README.md'), 'readme');
  assert.equal(conventionalFileRole('Readme.zh-CN.md'), 'readme');
  assert.equal(conventionalFileRole('LICENSE'), 'license');
  assert.equal(conventionalFileRole('LICENCE.txt'), 'license');
  assert.equal(conventionalFileRole('COPYING.rst'), 'license');
  assert.equal(conventionalFileRole('CHANGELOG.adoc'), 'changelog');
  assert.equal(conventionalFileRole('CONTRIBUTING.rst'), 'contributing');
  assert.equal(conventionalFileRole('SECURITY.txt'), 'security');
  assert.equal(conventionalFileRole('CODE_OF_CONDUCT.md'), 'code-of-conduct');
});

test('约定文件图标：只有完整固定名称的仓库元文件可命中', () => {
  assert.equal(conventionalFileRole('CODEOWNERS'), 'codeowners');
  assert.equal(conventionalFileRole('codeowners.md'), null);
});

test('约定文件图标：只有角色名加受限文档后缀才命中', () => {
  assert.equal(conventionalFileRole('README.zh-CN.md'), 'readme');
  assert.equal(conventionalFileRole('CHANGELOG.release-2.mdx'), 'changelog');
  assert.equal(conventionalFileRole('README.js'), null);
  assert.equal(conventionalFileRole('README-generator.md'), null);
  assert.equal(conventionalFileRole('license-parser.go'), null);
  assert.equal(conventionalFileRole('README..md'), null);
  assert.equal(conventionalFileRole('README.md.bak'), null);
});

test('约定文件图标：空值和非字符串不命中', () => {
  assert.equal(conventionalFileRole(''), null);
  assert.equal(conventionalFileRole(null), null);
  assert.equal(conventionalFileRole(undefined), null);
});

test('文件树接入：约定名称在扩展名判断之前解析并由独立图标映射渲染', async () => {
  const js = await readFile(new URL('./app.js', import.meta.url), 'utf8');
  assert.match(js, /import \{ conventionalFileBadge, conventionalFileRole \} from '\.\/fileicons\.js'/);
  assert.match(js, /const CONVENTIONAL_FILE_SPECS = \{/);
  assert.match(js, /const role = conventionalFileRole\(name\);/);
  assert.ok(js.indexOf('const role = conventionalFileRole(name);') < js.indexOf("const ext = base.includes('.')"));
  assert.match(js, /badge: conventionalFileBadge\(name\)/);
  for (const marker of ['SVG_AGENT', 'SVG_BOOK', 'SVG_LICENSE', 'SVG_HISTORY', 'SVG_CONTRIBUTE', 'SVG_SHIELD', 'SVG_COMMUNITY', 'SVG_OWNERS']) {
    assert.match(js, new RegExp(`const ${marker} =`), `缺少 ${marker} 图标`);
  }
});
