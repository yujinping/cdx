import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

import { clipboardImageName, clipboardPastePlan, PASTE_IMAGE_TYPES } from './contextmenu.js';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

const item = (...types) => ({ types });

test('剪贴板图片类型与 /api/upload 白名单一致', () => {
  assert.deepEqual(PASTE_IMAGE_TYPES, ['image/png', 'image/jpeg', 'image/gif', 'image/webp']);
});

test('图片剪贴板生成可上传的图片计划，并保留来源 item', () => {
  const shot = item('image/png');
  const plan = clipboardPastePlan([shot]);
  assert.equal(plan.text, false);
  assert.equal(plan.unsupported, 0);
  assert.equal(plan.images.length, 1);
  assert.equal(plan.images[0].item, shot);
  assert.equal(plan.images[0].type, 'image/png');
});

test('同一 item 多类型时只取第一个受支持的图片类型', () => {
  const plan = clipboardPastePlan([item('text/html', 'image/jpeg', 'image/png')]);
  assert.deepEqual(plan.images.map((img) => img.type), ['image/jpeg']);
  assert.equal(plan.text, false);
});

test('文本与图片同时存在时两者都记录', () => {
  const plan = clipboardPastePlan([item('text/plain', 'image/png'), item('text/plain')]);
  assert.equal(plan.text, true);
  assert.equal(plan.images.length, 1);
});

test('空剪贴板与仅不支持图片分别标记', () => {
  assert.deepEqual(clipboardPastePlan([]), { images: [], text: false, unsupported: 0 });
  assert.deepEqual(clipboardPastePlan(null), { images: [], text: false, unsupported: 0 });
  const tiff = clipboardPastePlan([item('image/tiff'), item('text/uri-list')]);
  assert.deepEqual(tiff, { images: [], text: false, unsupported: 1 });
});

test('多图按序编号，单图用默认名，jpeg 映射为 jpg', () => {
  assert.equal(clipboardImageName('image/png', 0, 1), 'clipboard.png');
  assert.equal(clipboardImageName('image/png', 0, 2), 'clipboard-1.png');
  assert.equal(clipboardImageName('image/png', 1, 2), 'clipboard-2.png');
  assert.equal(clipboardImageName('image/jpeg', 3, 4), 'clipboard-4.jpg');
  assert.equal(clipboardImageName('image/webp', 0, 1), 'clipboard.webp');
});

test('主输入框粘贴改用 clipboard.read 并复用上传链路，read 缺失时回退 readText', async () => {
  const js = await read('app.js');
  assert.match(js, /navigator\.clipboard\?\.read/);
  assert.match(js, /clipboardPastePlan\(items\)/);
  assert.match(js, /\.getType\(type\)/);
  assert.match(js, /new File\(\[blob\], clipboardImageName\(/);
  assert.match(js, /await addFiles\(/);
  assert.match(js, /async function addFiles\(files\)[\s\S]{0,620}\/api\/upload/);
});

test('粘贴提示区分空剪贴板、权限失败与不支持的图片格式', async () => {
  const js = await read('app.js');
  assert.match(js, /剪贴板里没有可粘贴的内容/);
  assert.doesNotMatch(js, /剪贴板里没有可粘贴的文字/);
  assert.match(js, /无法读取剪贴板，请允许访问后重试或使用 ⌘V \/ Ctrl\+V/);
  assert.match(js, /剪贴板里的图片格式不支持/);
});

test('附件按上传路径判重，重复时只提示一次相同图片已在附件中', async () => {
  const js = await read('app.js');
  assert.match(js, /相同图片已在附件中/);
  assert.match(js, /state\.images\.some\(\(img\) => img\.path === j\.path\)/);
  assert.match(js, /state\.images\.some\(\(img\) => img\.path === j\.path\)[\s\S]{0,240}continue;/);
  assert.match(js, /dupToast|dupNotified|duplicateToast/);
});

test('粘贴可用状态在浏览器仅支持 read 时仍然可用', async () => {
  const js = await read('app.js');
  const at = js.indexOf('function composerMenuItems(');
  const block = js.slice(at, at + 900);
  assert.match(block, /canPaste:/);
  assert.match(block, /clipboard\?\.read\b/);
  assert.match(block, /clipboard\?\.readText/);
});
